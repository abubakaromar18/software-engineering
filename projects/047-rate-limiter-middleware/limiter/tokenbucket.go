package limiter

import (
	"math"
	"time"
)

// TokenBucket admits bursts of up to Burst requests, then sustains Rate.
//
// Each key owns a bucket holding at most Burst tokens. Tokens are added
// continuously at Rate; each request removes one. Instead of a background
// goroutine "dripping" tokens in, the refill is computed lazily from the time
// elapsed since the last request, so state is just two numbers per key.
type TokenBucket struct {
	rate   Rate
	burst  int
	perSec float64
	clock  Clock
	store  *store[tokenState]
}

type tokenState struct {
	tokens float64
	last   time.Time
}

// NewTokenBucket returns a token bucket limiter.
func NewTokenBucket(rate Rate, burst int, opts ...Option) (*TokenBucket, error) {
	if err := rate.validate(); err != nil {
		return nil, err
	}
	if err := validateBurst(burst); err != nil {
		return nil, err
	}
	o := buildOptions(opts)
	// A key may only be forgotten once its bucket would have refilled anyway;
	// otherwise eviction would hand a client a fresh burst early.
	if err := validateIdleTTL(o.idleTTL, time.Duration(burst)*rate.Interval()); err != nil {
		return nil, err
	}
	return &TokenBucket{
		rate:   rate,
		burst:  burst,
		perSec: rate.PerSecond(),
		clock:  o.clock,
		store:  newStore[tokenState](o.idleTTL),
	}, nil
}

// Allow implements Limiter.
func (tb *TokenBucket) Allow(key string) Decision {
	now := tb.clock.Now()
	init := func() tokenState { return tokenState{tokens: float64(tb.burst), last: now} }

	return tb.store.update(key, now, init, func(s *tokenState) Decision {
		tb.refill(s, now)

		d := Decision{Limit: tb.burst}
		if s.tokens >= 1 {
			s.tokens--
			d.Allowed = true
		} else {
			d.RetryAfter = durationFromSeconds((1 - s.tokens) / tb.perSec)
		}
		d.Remaining = int(math.Floor(s.tokens))
		d.ResetAfter = durationFromSeconds((float64(tb.burst) - s.tokens) / tb.perSec)
		return d
	})
}

func (tb *TokenBucket) refill(s *tokenState, now time.Time) {
	elapsed := now.Sub(s.last)
	if elapsed <= 0 {
		return // clock did not move (or went backwards): add nothing
	}
	s.tokens = math.Min(float64(tb.burst), s.tokens+elapsed.Seconds()*tb.perSec)
	s.last = now
}
