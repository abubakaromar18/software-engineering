package limiter

import (
	"math"
	"time"
)

// SlidingWindowLog is the exact sliding window: it remembers the timestamp of
// every admitted request in the last Period and admits a new one only while
// fewer than Limit remain. Exact, but memory is O(Limit) per key.
type SlidingWindowLog struct {
	rate  Rate
	clock Clock
	store *store[logState]
}

// logState is a fixed-size ring of admission timestamps, oldest at head.
// Using a ring (rather than re-slicing) means no allocation after the first
// request for a key.
type logState struct {
	times []time.Time
	head  int
	count int
}

func (l *logState) oldest() time.Time { return l.times[l.head] }

func (l *logState) newest() time.Time {
	return l.times[(l.head+l.count-1)%len(l.times)]
}

func (l *logState) popOldest() {
	l.head = (l.head + 1) % len(l.times)
	l.count--
}

func (l *logState) push(t time.Time) {
	l.times[(l.head+l.count)%len(l.times)] = t
	l.count++
}

// NewSlidingWindowLog returns an exact sliding-window limiter.
func NewSlidingWindowLog(rate Rate, opts ...Option) (*SlidingWindowLog, error) {
	if err := rate.validate(); err != nil {
		return nil, err
	}
	o := buildOptions(opts)
	if err := validateIdleTTL(o.idleTTL, rate.Period); err != nil {
		return nil, err
	}
	return &SlidingWindowLog{rate: rate, clock: o.clock, store: newStore[logState](o.idleTTL)}, nil
}

// Allow implements Limiter.
func (sw *SlidingWindowLog) Allow(key string) Decision {
	now := sw.clock.Now()
	init := func() logState { return logState{times: make([]time.Time, sw.rate.Limit)} }

	return sw.store.update(key, now, init, func(s *logState) Decision {
		// Drop timestamps that have slid out of the window (now-Period, now].
		cutoff := now.Add(-sw.rate.Period)
		for s.count > 0 && !s.oldest().After(cutoff) {
			s.popOldest()
		}

		d := Decision{Limit: sw.rate.Limit}
		if s.count < sw.rate.Limit {
			s.push(now)
			d.Allowed = true
		} else {
			d.RetryAfter = s.oldest().Add(sw.rate.Period).Sub(now)
		}
		d.Remaining = sw.rate.Limit - s.count
		if s.count > 0 {
			d.ResetAfter = s.newest().Add(sw.rate.Period).Sub(now)
		}
		return d
	})
}

// SlidingWindowCounter approximates a sliding window with two fixed-window
// counters: the current window's count plus the previous window's count
// weighted by how much of it still overlaps the sliding window. O(1) memory
// per key; the estimate assumes requests in the previous window were evenly
// spread, so it can be off when they were not (see README).
type SlidingWindowCounter struct {
	rate  Rate
	clock Clock
	store *store[counterState]
}

type counterState struct {
	windowStart time.Time
	curr, prev  int
}

// NewSlidingWindowCounter returns an approximate sliding-window limiter.
func NewSlidingWindowCounter(rate Rate, opts ...Option) (*SlidingWindowCounter, error) {
	if err := rate.validate(); err != nil {
		return nil, err
	}
	o := buildOptions(opts)
	// Two windows of history are needed before a key is back to zero.
	if err := validateIdleTTL(o.idleTTL, 2*rate.Period); err != nil {
		return nil, err
	}
	return &SlidingWindowCounter{rate: rate, clock: o.clock, store: newStore[counterState](o.idleTTL)}, nil
}

// Allow implements Limiter.
func (sc *SlidingWindowCounter) Allow(key string) Decision {
	now := sc.clock.Now()
	period := sc.rate.Period
	start := now.Truncate(period)
	init := func() counterState { return counterState{windowStart: start} }

	return sc.store.update(key, now, init, func(s *counterState) Decision {
		sc.roll(s, start)

		elapsed := now.Sub(s.windowStart)
		limit := float64(sc.rate.Limit)
		estimate := func() float64 {
			weight := 1 - elapsed.Seconds()/period.Seconds()
			return float64(s.prev)*weight + float64(s.curr)
		}

		d := Decision{Limit: sc.rate.Limit}
		if estimate()+1 <= limit {
			s.curr++
			d.Allowed = true
		} else {
			d.RetryAfter = sc.retryAfter(s, elapsed)
		}
		d.Remaining = int(math.Max(0, math.Floor(limit-estimate())))
		windowLeft := period - elapsed
		switch {
		case s.curr > 0:
			d.ResetAfter = windowLeft + period // current count decays through the next window
		case s.prev > 0:
			d.ResetAfter = windowLeft
		}
		return d
	})
}

// roll advances the fixed windows so that s.windowStart == start.
func (sc *SlidingWindowCounter) roll(s *counterState, start time.Time) {
	if !start.After(s.windowStart) {
		return
	}
	if start.Sub(s.windowStart) == sc.rate.Period {
		s.prev = s.curr // we moved exactly one window ahead
	} else {
		s.prev = 0 // idle for two or more windows: no overlap left
	}
	s.curr = 0
	s.windowStart = start
}

// retryAfter solves for the earliest time the estimate drops to Limit-1 so
// one more request fits. elapsed is the offset into the current window.
func (sc *SlidingWindowCounter) retryAfter(s *counterState, elapsed time.Duration) time.Duration {
	p := sc.rate.Period.Seconds()
	room := float64(sc.rate.Limit - 1)
	var wait float64
	if float64(s.curr) > room {
		// The current window alone is full: wait into the next window until
		// curr*(1 - t/p) <= room.
		wait = (p - elapsed.Seconds()) + p*(1-room/float64(s.curr))
	} else {
		// The previous window's weighted share must decay:
		// prev*(1 - e/p) + curr <= room  =>  e >= p*(1 - (room-curr)/prev).
		wait = p*(1-(room-float64(s.curr))/float64(s.prev)) - elapsed.Seconds()
	}
	return max(durationFromSeconds(wait), time.Nanosecond)
}
