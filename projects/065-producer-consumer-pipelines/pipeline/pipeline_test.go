package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func ints(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = i
	}
	return s
}

func double(_ context.Context, v int) (int, error) { return v * 2, nil }

// assertNoLeaks fails if goroutines started during the test are still alive
// shortly after it finishes. Goroutine exit is asynchronous, so it polls.
func assertNoLeaks(t *testing.T) {
	t.Helper()
	before := runtime.NumGoroutine()
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for runtime.NumGoroutine() > before {
			if time.Now().After(deadline) {
				buf := make([]byte, 1<<16)
				n := runtime.Stack(buf, true)
				t.Fatalf("goroutine leak: %d before, %d after\n%s", before, runtime.NumGoroutine(), buf[:n])
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func TestMapFanOutProcessesEveryItemOnce(t *testing.T) {
	assertNoLeaks(t)
	p := New(context.Background())
	src := FromSlice(p, "src", ints(1000))
	out := Map(p, "double", src, double, Workers(8), Buffer(4))

	got, err := Collect(p, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	slices.Sort(got)
	for i, v := range got {
		if v != i*2 {
			t.Fatalf("got[%d] = %d, want %d", i, v, i*2)
		}
	}
	if len(got) != 1000 {
		t.Fatalf("len = %d, want 1000", len(got))
	}
}

func TestOrderedMapPreservesInputOrder(t *testing.T) {
	assertNoLeaks(t)
	p := New(context.Background())
	src := FromSlice(p, "src", ints(300))
	// Random per-item latency makes workers finish out of order.
	jitter := func(_ context.Context, v int) (int, error) {
		time.Sleep(time.Duration(rand.IntN(300)) * time.Microsecond)
		return v * 2, nil
	}
	got, err := Collect(p, OrderedMap(p, "double", src, jitter, Workers(16)))
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range got {
		if v != i*2 {
			t.Fatalf("out of order at %d: got %d", i, v)
		}
	}
	if len(got) != 300 {
		t.Fatalf("len = %d, want 300", len(got))
	}
}

func TestOrderedMapBoundsInFlightItems(t *testing.T) {
	assertNoLeaks(t)
	const workers = 3
	p := New(context.Background())
	var started atomic.Int64
	release := make(chan struct{})

	src := FromSlice(p, "src", ints(100))
	slowFirst := func(_ context.Context, v int) (int, error) {
		started.Add(1)
		if v == 0 {
			<-release // item 0 stalls; nothing can be emitted until it finishes
		}
		return v, nil
	}
	out := OrderedMap(p, "ordered", src, slowFirst, Workers(workers))

	time.Sleep(50 * time.Millisecond)
	if s := started.Load(); s > 2*workers {
		t.Fatalf("%d items started while head was blocked; window is %d", s, 2*workers)
	}
	close(release)

	got, err := Collect(p, out)
	if err != nil || len(got) != 100 {
		t.Fatalf("len=%d err=%v", len(got), err)
	}
}

func TestSkipDropsItemsAndIsCounted(t *testing.T) {
	p := New(context.Background())
	src := FromSlice(p, "src", ints(10))
	odd := Filter(p, "odd", src, func(v int) bool { return v%2 == 1 })
	evenSkip := OrderedMap(p, "skip3", odd, func(_ context.Context, v int) (int, error) {
		if v == 3 {
			return 0, ErrSkip
		}
		return v, nil
	}, Workers(2))

	got, err := Collect(p, evenSkip)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{1, 5, 7, 9}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	stats := p.Stats()
	want := []StageStats{
		{Name: "src", In: 0, Out: 10},
		{Name: "odd", In: 10, Out: 5, Dropped: 5},
		{Name: "skip3", In: 5, Out: 4, Dropped: 1},
	}
	if !slices.Equal(stats, want) {
		t.Fatalf("stats = %+v\nwant   %+v", stats, want)
	}
}

func TestStageErrorCancelsWholePipeline(t *testing.T) {
	assertNoLeaks(t)
	boom := errors.New("boom")
	p := New(context.Background())

	// An infinite source: only cancellation can stop it.
	src := Generate(p, "forever", func(ctx context.Context, emit func(int) bool) error {
		for i := 0; ; i++ {
			if !emit(i) {
				return nil
			}
		}
	})
	failing := Map(p, "fail-at-50", src, func(_ context.Context, v int) (int, error) {
		if v == 50 {
			return 0, boom
		}
		return v, nil
	}, Workers(4))

	_, err := Collect(p, failing)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wrapping %v", err, boom)
	}
	if want := `stage "fail-at-50": boom`; err.Error() != want {
		t.Fatalf("err = %q, want %q", err.Error(), want)
	}
}

func TestParentCancellationStopsPipeline(t *testing.T) {
	assertNoLeaks(t)
	ctx, cancel := context.WithCancel(context.Background())
	p := New(ctx)
	src := Generate(p, "forever", func(ctx context.Context, emit func(int) bool) error {
		for i := 0; emit(i); i++ {
		}
		return nil
	}, Buffer(8))
	ordered := OrderedMap(p, "ordered", src, double, Workers(4))
	batched := Batch(p, "batch", ordered, 10, time.Millisecond)

	var seen atomic.Int64
	ForEach(p, "sink", batched, func(_ context.Context, b []int) error {
		if seen.Add(1) == 20 {
			cancel()
		}
		return nil
	})
	if err := p.Wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestPanicIsRecoveredAsError(t *testing.T) {
	assertNoLeaks(t)
	p := New(context.Background())
	src := FromSlice(p, "src", ints(10))
	out := Map(p, "panics", src, func(_ context.Context, v int) (int, error) {
		if v == 5 {
			panic("bad item")
		}
		return v, nil
	})
	_, err := Collect(p, out)
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != "bad item" || len(pe.Stack) == 0 {
		t.Fatalf("err = %v, want *PanicError with stack", err)
	}
}

func TestBoundedChannelsApplyBackpressure(t *testing.T) {
	assertNoLeaks(t)
	const buffer, workers = 4, 2
	var produced, consumed atomic.Int64
	var maxAhead int64

	p := New(context.Background())
	src := Generate(p, "src", func(ctx context.Context, emit func(int) bool) error {
		for i := range 200 {
			if !emit(i) {
				return nil
			}
			produced.Add(1)
		}
		return nil
	}, Buffer(buffer))
	mapped := Map(p, "map", src, double, Workers(workers), Buffer(buffer))
	ForEach(p, "slow-sink", mapped, func(context.Context, int) error {
		if ahead := produced.Load() - consumed.Load(); ahead > maxAhead {
			maxAhead = ahead
		}
		time.Sleep(200 * time.Microsecond)
		consumed.Add(1)
		return nil
	})
	if err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	// Items can only be parked in: src buffer, one per map worker, map
	// buffer, the one the sink is handling, plus one counting race.
	if bound := int64(buffer + workers + buffer + 2); maxAhead > bound {
		t.Fatalf("producer ran %d items ahead; bounded channels should cap it at %d", maxAhead, bound)
	}
}

func TestBatchFlushesBySizeAndOnClose(t *testing.T) {
	p := New(context.Background())
	got, err := Collect(p, Batch(p, "b", FromSlice(p, "src", ints(7)), 3, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]int{{0, 1, 2}, {3, 4, 5}, {6}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBatchFlushesPartialBatchAfterMaxWait(t *testing.T) {
	assertNoLeaks(t)
	p := New(context.Background())
	in := make(chan int)
	batches := Batch(p, "b", in, 100, 20*time.Millisecond)

	in <- 1
	in <- 2
	select {
	case b := <-batches:
		if !slices.Equal(b, []int{1, 2}) {
			t.Fatalf("got %v", b)
		}
	case <-time.After(time.Second):
		t.Fatal("partial batch was not flushed by maxWait")
	}
	close(in)
	if rest, err := Collect(p, batches); err != nil || len(rest) != 0 {
		t.Fatalf("rest=%v err=%v", rest, err)
	}
}

func TestMergeFansIn(t *testing.T) {
	assertNoLeaks(t)
	p := New(context.Background())
	a := FromSlice(p, "a", []int{1, 2, 3})
	b := FromSlice(p, "b", []int{10, 20})
	c := FromSlice(p, "c", []int{})
	got, err := Collect(p, Merge(p, "merge", []<-chan int{a, b, c}))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []int{1, 2, 3, 10, 20}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPartitionKeepsPerKeyOrder(t *testing.T) {
	assertNoLeaks(t)
	type event struct{ key, seq int }
	var events []event
	for seq := range 100 {
		events = append(events, event{key: seq % 7, seq: seq})
	}

	p := New(context.Background())
	parts := Partition(p, "by-key", FromSlice(p, "src", events), 3,
		func(e event) uint64 { return uint64(e.key) })

	// One sequential consumer per partition; results are merged afterwards.
	var outs []<-chan event
	for i, part := range parts {
		outs = append(outs, Map(p, fmt.Sprintf("consumer-%d", i), part,
			func(_ context.Context, e event) (event, error) { return e, nil }))
	}
	got, err := Collect(p, Merge(p, "merge", outs))
	if err != nil {
		t.Fatal(err)
	}
	last := map[int]int{}
	for _, e := range got {
		if prev, ok := last[e.key]; ok && e.seq < prev {
			t.Fatalf("key %d out of order: %d after %d", e.key, e.seq, prev)
		}
		last[e.key] = e.seq
	}
	if len(got) != 100 {
		t.Fatalf("len = %d", len(got))
	}
}

func TestDuplicateStageNamePanics(t *testing.T) {
	p := New(context.Background())
	FromSlice(p, "dup", []int{})
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for duplicate stage name")
		}
		_ = p.Wait()
	}()
	FromSlice(p, "dup", []int{})
}

func BenchmarkMapWorkers(b *testing.B) {
	work := func(_ context.Context, v int) (int, error) {
		time.Sleep(50 * time.Microsecond) // simulated I/O
		return v, nil
	}
	for _, w := range []int{1, 4, 16} {
		b.Run(fmt.Sprintf("workers=%d", w), func(b *testing.B) {
			for range b.N {
				p := New(context.Background())
				out := Map(p, "work", FromSlice(p, "src", ints(256)), work, Workers(w), Buffer(16))
				if _, err := Collect(p, out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
