package limiter

import "time"

// LeakyBucket is the "leaky bucket as a queue": requests pour into a bucket
// of Capacity slots and leak out at exactly Rate. Unlike the token bucket it
// never lets a burst through at once; it *shapes* traffic by assigning each
// admitted request a Delay so that requests leave evenly spaced.
//
// The queue is virtual. Rather than storing pending requests we store only
// the time the next free departure slot opens (the "theoretical departure
// time"), as in the Generic Cell Rate Algorithm. A request arriving at now
// would wait max(0, nextFree-now); if that wait exceeds what Capacity slots
// can hold it overflows and is rejected.
type LeakyBucket struct {
	capacity int
	interval time.Duration
	maxWait  time.Duration
	clock    Clock
	store    *store[leakyState]
}

type leakyState struct {
	nextFree time.Time
}

// NewLeakyBucket returns a leaky bucket limiter. capacity is the maximum
// number of requests queued or in service at once; capacity 1 means pure
// policing at Rate with no queueing.
func NewLeakyBucket(rate Rate, capacity int, opts ...Option) (*LeakyBucket, error) {
	if err := rate.validate(); err != nil {
		return nil, err
	}
	if err := validateBurst(capacity); err != nil {
		return nil, err
	}
	o := buildOptions(opts)
	interval := rate.Interval()
	if err := validateIdleTTL(o.idleTTL, time.Duration(capacity)*interval); err != nil {
		return nil, err
	}
	return &LeakyBucket{
		capacity: capacity,
		interval: interval,
		maxWait:  time.Duration(capacity-1) * interval,
		clock:    o.clock,
		store:    newStore[leakyState](o.idleTTL),
	}, nil
}

// Allow implements Limiter. An allowed Decision may carry a Delay; callers
// that shape traffic should hold the request that long before serving it.
func (lb *LeakyBucket) Allow(key string) Decision {
	now := lb.clock.Now()
	init := func() leakyState { return leakyState{nextFree: now} }

	return lb.store.update(key, now, init, func(s *leakyState) Decision {
		if s.nextFree.Before(now) {
			s.nextFree = now // the bucket has drained completely
		}
		wait := s.nextFree.Sub(now)

		d := Decision{Limit: lb.capacity}
		if wait > lb.maxWait {
			// Overflow: retry once enough has leaked for a slot to open.
			d.RetryAfter = wait - lb.maxWait
			d.Remaining = 0
			d.ResetAfter = wait
			return d
		}

		d.Allowed = true
		d.Delay = wait
		s.nextFree = s.nextFree.Add(lb.interval)
		// Further requests arriving now would wait wait+k*interval; count the
		// k that still fit within maxWait.
		d.Remaining = int((lb.maxWait - wait) / lb.interval)
		d.ResetAfter = s.nextFree.Sub(now)
		return d
	})
}
