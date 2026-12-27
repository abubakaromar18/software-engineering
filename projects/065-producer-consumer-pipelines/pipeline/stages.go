package pipeline

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Func transforms one item. Returning ErrSkip drops the item; any other
// error fails the whole pipeline.
type Func[In, Out any] func(ctx context.Context, v In) (Out, error)

// Map applies fn to every item. With Workers(n) it fans out to n goroutines
// reading from the same input channel and fans their results back in to one
// output channel. Output order is therefore NOT guaranteed when n > 1; use
// OrderedMap when it matters.
func Map[In, Out any](p *Pipeline, name string, in <-chan In, fn Func[In, Out], opts ...Option) <-chan Out {
	cfg := newConfig(opts)
	st := p.register(name)
	out := make(chan Out, cfg.buffer)

	var workers sync.WaitGroup
	workers.Add(cfg.workers)
	for range cfg.workers {
		p.Go(func(ctx context.Context) error {
			defer workers.Done()
			for {
				v, ok := recv(ctx, in)
				if !ok {
					return nil
				}
				st.in.Add(1)
				r, err := fn(ctx, v)
				switch {
				case errors.Is(err, ErrSkip):
					st.dropped.Add(1)
					continue
				case err != nil:
					return stageError(name, err)
				}
				if !send(ctx, out, r) {
					return nil
				}
				st.out.Add(1)
			}
		})
	}
	// Fan-in: the output closes only after the last worker is done, so
	// downstream sees exactly one close no matter how many workers there are.
	p.Go(func(context.Context) error {
		workers.Wait()
		close(out)
		return nil
	})
	return out
}

// Filter keeps the items for which keep returns true.
func Filter[T any](p *Pipeline, name string, in <-chan T, keep func(T) bool, opts ...Option) <-chan T {
	return Map(p, name, in, func(_ context.Context, v T) (T, error) {
		if keep(v) {
			return v, nil
		}
		return v, ErrSkip
	}, opts...)
}

// OrderedMap is like Map with a worker pool, but emits results in input
// order. Items are tagged with a sequence number, processed concurrently, and
// re-sequenced by a single goroutine.
//
// Memory stays bounded: a dispatcher may have at most 2*workers items in
// flight (a counting semaphore), so a single slow item can stall the stage
// but can never make the reorder buffer grow without limit.
func OrderedMap[In, Out any](p *Pipeline, name string, in <-chan In, fn Func[In, Out], opts ...Option) <-chan Out {
	cfg := newConfig(opts)
	st := p.register(name)
	window := 2 * cfg.workers

	type job struct {
		seq uint64
		v   In
	}
	type result struct {
		seq  uint64
		v    Out
		skip bool
	}

	slots := make(chan struct{}, window) // counting semaphore of in-flight items
	jobs := make(chan job)
	results := make(chan result, window)
	out := make(chan Out, cfg.buffer)

	// Dispatcher: acquire a slot, then hand the next item to any free worker.
	p.Go(func(ctx context.Context) error {
		defer close(jobs)
		for seq := uint64(0); ; seq++ {
			if !send(ctx, slots, struct{}{}) {
				return nil
			}
			v, ok := recv(ctx, in)
			if !ok {
				return nil
			}
			st.in.Add(1)
			if !send(ctx, jobs, job{seq: seq, v: v}) {
				return nil
			}
		}
	})

	var workers sync.WaitGroup
	workers.Add(cfg.workers)
	for range cfg.workers {
		p.Go(func(ctx context.Context) error {
			defer workers.Done()
			for j := range jobs {
				r, err := fn(ctx, j.v)
				skip := errors.Is(err, ErrSkip)
				if err != nil && !skip {
					return stageError(name, err)
				}
				if !send(ctx, results, result{seq: j.seq, v: r, skip: skip}) {
					return nil
				}
			}
			return nil
		})
	}
	p.Go(func(context.Context) error {
		workers.Wait()
		close(results)
		return nil
	})

	// Re-sequencer: buffer out-of-order results until the next expected one
	// arrives, then flush the contiguous run and release their slots.
	p.Go(func(ctx context.Context) error {
		defer close(out)
		pending := make(map[uint64]result, window)
		var next uint64
		for r := range results {
			pending[r.seq] = r
			for {
				cur, ok := pending[next]
				if !ok {
					break
				}
				delete(pending, next)
				next++
				<-slots
				if cur.skip {
					st.dropped.Add(1)
					continue
				}
				if !send(ctx, out, cur.v) {
					return nil
				}
				st.out.Add(1)
			}
		}
		return nil
	})
	return out
}

// Batch groups items into slices of up to size elements. A partial batch is
// flushed when maxWait has elapsed since its first item arrived (if maxWait
// > 0) and when the input closes, so latency stays bounded under low load
// while throughput benefits from batching under high load.
func Batch[T any](p *Pipeline, name string, in <-chan T, size int, maxWait time.Duration, opts ...Option) <-chan []T {
	if size < 1 {
		panic("pipeline: Batch size must be at least 1")
	}
	cfg := newConfig(opts)
	st := p.register(name)
	out := make(chan []T, cfg.buffer)

	p.Go(func(ctx context.Context) error {
		defer close(out)
		buf := make([]T, 0, size)
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		defer timer.Stop()
		var deadline <-chan time.Time // nil (never fires) while no batch is open

		flush := func() bool {
			timer.Stop()
			deadline = nil
			if len(buf) == 0 {
				return true
			}
			b := buf
			buf = make([]T, 0, size)
			if !send(ctx, out, b) {
				return false
			}
			st.out.Add(1)
			return true
		}

		for {
			select {
			case <-ctx.Done():
				return nil
			case <-deadline:
				if !flush() {
					return nil
				}
			case v, ok := <-in:
				if !ok {
					flush()
					return nil
				}
				st.in.Add(1)
				buf = append(buf, v)
				if len(buf) == 1 && maxWait > 0 {
					timer.Reset(maxWait)
					deadline = timer.C
				}
				if len(buf) >= size && !flush() {
					return nil
				}
			}
		}
	})
	return out
}

// Merge fans in several channels into one. Ordering between inputs is not
// defined; the output closes once every input has closed.
func Merge[T any](p *Pipeline, name string, ins []<-chan T, opts ...Option) <-chan T {
	cfg := newConfig(opts)
	st := p.register(name)
	out := make(chan T, cfg.buffer)

	var forwarders sync.WaitGroup
	forwarders.Add(len(ins))
	for _, in := range ins {
		p.Go(func(ctx context.Context) error {
			defer forwarders.Done()
			for {
				v, ok := recv(ctx, in)
				if !ok {
					return nil
				}
				st.in.Add(1)
				if !send(ctx, out, v) {
					return nil
				}
				st.out.Add(1)
			}
		})
	}
	p.Go(func(context.Context) error {
		forwarders.Wait()
		close(out)
		return nil
	})
	return out
}

// Partition fans out by key: each item goes to exactly one of n outputs,
// chosen by key(v) % n. Unlike a shared-channel worker pool, this guarantees
// that all items with the same key are handled by the same consumer, in
// order — the basis for per-key sequential processing.
func Partition[T any](p *Pipeline, name string, in <-chan T, n int, key func(T) uint64, opts ...Option) []<-chan T {
	if n < 1 {
		panic("pipeline: Partition needs at least one output")
	}
	cfg := newConfig(opts)
	st := p.register(name)
	outs := make([]chan T, n)
	ro := make([]<-chan T, n)
	for i := range outs {
		outs[i] = make(chan T, cfg.buffer)
		ro[i] = outs[i]
	}

	p.Go(func(ctx context.Context) error {
		defer func() {
			for _, c := range outs {
				close(c)
			}
		}()
		for {
			v, ok := recv(ctx, in)
			if !ok {
				return nil
			}
			st.in.Add(1)
			if !send(ctx, outs[key(v)%uint64(n)], v) {
				return nil
			}
			st.out.Add(1)
		}
	})
	return ro
}
