package limiter

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func newClock() *FakeClock { return NewFakeClock(epoch) }

// allowN calls Allow n times and returns how many were admitted.
func allowN(l Limiter, key string, n int) int {
	admitted := 0
	for range n {
		if l.Allow(key).Allowed {
			admitted++
		}
	}
	return admitted
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// ---- Token bucket ----

func TestTokenBucketBurstThenRefill(t *testing.T) {
	clk := newClock()
	tb := must(NewTokenBucket(Rate{Limit: 2, Period: time.Second}, 5, WithClock(clk)))

	if got := allowN(tb, "a", 10); got != 5 {
		t.Fatalf("initial burst admitted %d, want 5", got)
	}

	d := tb.Allow("a")
	if d.Allowed || d.RetryAfter != 500*time.Millisecond {
		t.Fatalf("empty bucket: got %+v, want rejected with RetryAfter 500ms", d)
	}

	clk.Advance(500 * time.Millisecond) // exactly one token at 2/s
	if d := tb.Allow("a"); !d.Allowed || d.Remaining != 0 {
		t.Fatalf("after refill: got %+v, want allowed with 0 remaining", d)
	}
}

func TestTokenBucketCapsAtBurst(t *testing.T) {
	clk := newClock()
	tb := must(NewTokenBucket(Rate{Limit: 10, Period: time.Second}, 3, WithClock(clk)))
	allowN(tb, "a", 3)
	clk.Advance(time.Hour) // would be 36000 tokens if uncapped
	if got := allowN(tb, "a", 10); got != 3 {
		t.Fatalf("after long idle admitted %d, want burst of 3", got)
	}
}

func TestTokenBucketPartialRefillRetryAfter(t *testing.T) {
	clk := newClock()
	tb := must(NewTokenBucket(Rate{Limit: 1, Period: time.Second}, 1, WithClock(clk)))
	tb.Allow("a")
	clk.Advance(300 * time.Millisecond)
	d := tb.Allow("a")
	if d.Allowed || d.RetryAfter != 700*time.Millisecond {
		t.Fatalf("got %+v, want RetryAfter 700ms", d)
	}
	if d.ResetAfter != 700*time.Millisecond {
		t.Fatalf("ResetAfter = %s, want 700ms", d.ResetAfter)
	}
}

// ---- Leaky bucket ----

func TestLeakyBucketShapesWithDelays(t *testing.T) {
	clk := newClock()
	// 1 request per 100ms, queue of 3.
	lb := must(NewLeakyBucket(Rate{Limit: 10, Period: time.Second}, 3, WithClock(clk)))

	wantDelays := []time.Duration{0, 100 * time.Millisecond, 200 * time.Millisecond}
	wantRemaining := []int{2, 1, 0}
	for i, want := range wantDelays {
		d := lb.Allow("a")
		if !d.Allowed || d.Delay != want || d.Remaining != wantRemaining[i] {
			t.Fatalf("request %d: got %+v, want allowed delay=%s remaining=%d", i, d, want, wantRemaining[i])
		}
	}

	d := lb.Allow("a")
	if d.Allowed || d.RetryAfter != 100*time.Millisecond {
		t.Fatalf("overflow: got %+v, want rejected with RetryAfter 100ms", d)
	}

	clk.Advance(100 * time.Millisecond) // one slot has leaked out
	if d := lb.Allow("a"); !d.Allowed || d.Delay != 200*time.Millisecond {
		t.Fatalf("after leak: got %+v, want allowed delay 200ms", d)
	}
}

func TestLeakyBucketCapacityOneIsPurePolicing(t *testing.T) {
	clk := newClock()
	lb := must(NewLeakyBucket(Rate{Limit: 1, Period: time.Second}, 1, WithClock(clk)))
	if d := lb.Allow("a"); !d.Allowed || d.Delay != 0 {
		t.Fatalf("first: %+v", d)
	}
	if d := lb.Allow("a"); d.Allowed {
		t.Fatalf("second immediate request should be rejected: %+v", d)
	}
	clk.Advance(time.Second)
	if d := lb.Allow("a"); !d.Allowed || d.Delay != 0 {
		t.Fatalf("after one interval: %+v", d)
	}
}

// ---- Sliding window log ----

func TestSlidingWindowLogIsExact(t *testing.T) {
	clk := newClock()
	sw := must(NewSlidingWindowLog(Rate{Limit: 3, Period: time.Second}, WithClock(clk)))

	sw.Allow("a")                       // t=0
	clk.Advance(400 * time.Millisecond) // t=400
	sw.Allow("a")
	sw.Allow("a")
	d := sw.Allow("a")
	if d.Allowed || d.RetryAfter != 600*time.Millisecond {
		t.Fatalf("full window: got %+v, want RetryAfter 600ms (when t=0 slides out)", d)
	}

	clk.Advance(600 * time.Millisecond) // t=1000: the t=0 request leaves the window
	if d := sw.Allow("a"); !d.Allowed || d.Remaining != 0 {
		t.Fatalf("t=1000: got %+v, want allowed with 0 remaining", d)
	}
	if d := sw.Allow("a"); d.Allowed {
		t.Fatalf("t=1000 second request should be rejected: %+v", d)
	}
}

func TestSlidingWindowLogNoBoundaryBurst(t *testing.T) {
	// A fixed window would admit 2*limit around a window boundary; a sliding
	// window must not.
	clk := newClock()
	sw := must(NewSlidingWindowLog(Rate{Limit: 5, Period: time.Second}, WithClock(clk)))
	clk.Advance(900 * time.Millisecond)
	first := allowN(sw, "a", 5)
	clk.Advance(200 * time.Millisecond) // crosses the 1s boundary
	second := allowN(sw, "a", 5)
	if first != 5 || second != 0 {
		t.Fatalf("admitted %d then %d across boundary, want 5 then 0", first, second)
	}
}

// ---- Sliding window counter ----

func TestSlidingWindowCounterWeightsPreviousWindow(t *testing.T) {
	clk := newClock()
	sc := must(NewSlidingWindowCounter(Rate{Limit: 10, Period: time.Second}, WithClock(clk)))

	if got := allowN(sc, "a", 10); got != 10 {
		t.Fatalf("first window admitted %d, want 10", got)
	}

	// 25% into the next window, the previous window still counts 75%:
	// estimate = 10*0.75 = 7.5, so floor(10-7.5)=2 more fit.
	clk.Advance(1250 * time.Millisecond)
	if got := allowN(sc, "a", 10); got != 2 {
		t.Fatalf("25%% into next window admitted %d, want 2", got)
	}
	d := sc.Allow("a")
	if d.Allowed {
		t.Fatalf("should be rejected: %+v", d)
	}
	// estimate = 10*(1-e) + 2 <= 9  =>  e >= 0.3; we are at 0.25 => 50ms.
	if d.RetryAfter != 50*time.Millisecond {
		t.Fatalf("RetryAfter = %s, want 50ms", d.RetryAfter)
	}
	clk.Advance(d.RetryAfter)
	if !sc.Allow("a").Allowed {
		t.Fatal("request after RetryAfter should be admitted")
	}
}

func TestSlidingWindowCounterResetsAfterIdle(t *testing.T) {
	clk := newClock()
	sc := must(NewSlidingWindowCounter(Rate{Limit: 4, Period: time.Second}, WithClock(clk)))
	allowN(sc, "a", 4)
	clk.Advance(2500 * time.Millisecond) // two full windows later: no overlap
	if got := allowN(sc, "a", 10); got != 4 {
		t.Fatalf("after idle admitted %d, want 4", got)
	}
}

func TestSlidingWindowCounterRetryAfterWhenCurrentWindowFull(t *testing.T) {
	clk := newClock()
	sc := must(NewSlidingWindowCounter(Rate{Limit: 4, Period: time.Second}, WithClock(clk)))
	allowN(sc, "a", 4) // all at t=0, current window full
	d := sc.Allow("a")
	// Next window starts in 1s; then 4*(1-t) <= 3 needs t >= 0.25s.
	if d.Allowed || d.RetryAfter != 1250*time.Millisecond {
		t.Fatalf("got %+v, want RetryAfter 1.25s", d)
	}
	clk.Advance(d.RetryAfter - time.Millisecond)
	if sc.Allow("a").Allowed {
		t.Fatal("admitted before RetryAfter elapsed")
	}
	clk.Advance(time.Millisecond)
	if !sc.Allow("a").Allowed {
		t.Fatal("rejected once RetryAfter elapsed")
	}
}

// ---- Properties shared by every algorithm ----

func allLimiters(t *testing.T, clk Clock, rate Rate, burst int) map[Algorithm]Limiter {
	t.Helper()
	out := make(map[Algorithm]Limiter)
	for _, a := range Algorithms {
		l, err := New(Config{Algorithm: a, Rate: rate, Burst: burst}, WithClock(clk))
		if err != nil {
			t.Fatalf("New(%s): %v", a, err)
		}
		out[a] = l
	}
	return out
}

func TestKeysAreIndependent(t *testing.T) {
	for algo, l := range allLimiters(t, newClock(), Rate{Limit: 3, Period: time.Second}, 3) {
		t.Run(string(algo), func(t *testing.T) {
			allowN(l, "noisy", 100)
			if !l.Allow("quiet").Allowed {
				t.Fatal("one key exhausting its budget must not affect another")
			}
		})
	}
}

func TestRetryAfterIsHonest(t *testing.T) {
	// Waiting exactly RetryAfter must be enough to get admitted.
	for _, algo := range Algorithms {
		t.Run(string(algo), func(t *testing.T) {
			clk := newClock()
			clk.Advance(137 * time.Millisecond) // start off a window boundary
			l := must(New(Config{Algorithm: algo, Rate: Rate{Limit: 4, Period: time.Second}, Burst: 4}, WithClock(clk)))
			allowN(l, "a", 20)
			d := l.Allow("a")
			if d.Allowed || d.RetryAfter <= 0 {
				t.Fatalf("expected rejection with positive RetryAfter, got %+v", d)
			}
			clk.Advance(d.RetryAfter)
			if d := l.Allow("a"); !d.Allowed {
				t.Fatalf("still rejected after waiting RetryAfter: %+v", d)
			}
		})
	}
}

func TestNeverExceedsLimitOverAnyWindow(t *testing.T) {
	// Simulate a client hammering every 10ms for 5s and check that no
	// 1-second sliding window ever contains more than the allowed amount.
	// Bucket algorithms may legitimately admit burst + rate in a window.
	const limit = 5
	rate := Rate{Limit: limit, Period: time.Second}
	bound := map[Algorithm]int{
		TokenBucketAlgorithm:          limit + limit, // burst + refill during the window
		LeakyBucketAlgorithm:          limit + limit,
		SlidingWindowLogAlgorithm:     limit,
		SlidingWindowCounterAlgorithm: 2 * limit, // approximation's worst case
	}
	for _, algo := range Algorithms {
		t.Run(string(algo), func(t *testing.T) {
			clk := newClock()
			l := must(New(Config{Algorithm: algo, Rate: rate, Burst: limit}, WithClock(clk)))
			var admitted []time.Time
			for range 500 {
				if l.Allow("a").Allowed {
					admitted = append(admitted, clk.Now())
				}
				clk.Advance(10 * time.Millisecond)
			}
			for i := range admitted {
				n := 0
				for j := i; j < len(admitted) && admitted[j].Sub(admitted[i]) < time.Second; j++ {
					n++
				}
				if n > bound[algo] {
					t.Fatalf("%d admitted within 1s starting at %s, bound %d", n, admitted[i].Sub(epoch), bound[algo])
				}
			}
			// Long-run throughput must match the configured rate: ~5/s for 5s
			// plus the initial burst.
			if len(admitted) > 5*limit+limit+1 {
				t.Fatalf("admitted %d over 5s, more than rate allows", len(admitted))
			}
		})
	}
}

func TestConcurrentAllowAdmitsExactlyBudget(t *testing.T) {
	// With the clock frozen, N goroutines racing on one key must admit
	// exactly the budget: no lost updates, no double spending. Run with -race.
	for _, algo := range Algorithms {
		t.Run(string(algo), func(t *testing.T) {
			clk := newClock()
			l := must(New(Config{Algorithm: algo, Rate: Rate{Limit: 50, Period: time.Minute}, Burst: 50}, WithClock(clk)))
			var admitted atomic.Int64
			var wg sync.WaitGroup
			for range 32 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for range 20 {
						if l.Allow("shared").Allowed {
							admitted.Add(1)
						}
					}
				}()
			}
			wg.Wait()
			if got := admitted.Load(); got != 50 {
				t.Fatalf("admitted %d of 640 concurrent requests, want exactly 50", got)
			}
		})
	}
}

// ---- Store and configuration ----

func TestIdleKeysAreEvicted(t *testing.T) {
	clk := newClock()
	tb := must(NewTokenBucket(Rate{Limit: 1, Period: time.Second}, 1, WithClock(clk), WithIdleTTL(time.Minute)))
	for i := range 1000 {
		tb.Allow(fmt.Sprintf("client-%d", i))
	}
	if n := tb.store.len(); n != 1000 {
		t.Fatalf("tracking %d keys, want 1000", n)
	}
	clk.Advance(2 * time.Minute)
	// Touch every shard so each runs its sweep.
	for i := range 1000 {
		tb.Allow(fmt.Sprintf("new-%d", i))
	}
	if n := tb.store.len(); n != 1000 {
		t.Fatalf("after idle TTL tracking %d keys, want only the 1000 new ones", n)
	}
}

func TestConfigValidation(t *testing.T) {
	good := Rate{Limit: 10, Period: time.Second}
	cases := []struct {
		name string
		cfg  Config
		opts []Option
	}{
		{"zero limit", Config{Algorithm: TokenBucketAlgorithm, Rate: Rate{Limit: 0, Period: time.Second}, Burst: 1}, nil},
		{"negative period", Config{Algorithm: SlidingWindowLogAlgorithm, Rate: Rate{Limit: 1, Period: -time.Second}}, nil},
		{"zero burst", Config{Algorithm: LeakyBucketAlgorithm, Rate: good, Burst: 0}, nil},
		{"rate finer than 1ns", Config{Algorithm: TokenBucketAlgorithm, Rate: Rate{Limit: 10, Period: time.Nanosecond}, Burst: 1}, nil},
		{"unknown algorithm", Config{Algorithm: "fixed-window", Rate: good, Burst: 1}, nil},
		{"ttl shorter than recovery", Config{Algorithm: SlidingWindowCounterAlgorithm, Rate: good}, []Option{WithIdleTTL(time.Second)}},
		{"negative ttl", Config{Algorithm: TokenBucketAlgorithm, Rate: good, Burst: 1}, []Option{WithIdleTTL(-1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg, tc.opts...); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
	if _, err := New(Config{Algorithm: TokenBucketAlgorithm, Rate: good, Burst: 1}, WithIdleTTL(0)); err != nil {
		t.Fatalf("ttl 0 (never evict) should be valid: %v", err)
	}
}
