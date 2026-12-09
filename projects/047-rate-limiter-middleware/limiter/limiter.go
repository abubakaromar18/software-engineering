// Package limiter implements four classic rate-limiting algorithms behind one
// interface: token bucket, leaky bucket (as a queue), sliding window log and
// sliding window counter. Every limiter is keyed (one independent budget per
// client), safe for concurrent use, and driven by an injectable Clock.
package limiter

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Decision is the outcome of a single Allow call. It carries enough
// information for a caller to build standard rate-limit response headers.
type Decision struct {
	// Allowed reports whether the request may proceed.
	Allowed bool
	// Limit is the maximum number of requests the key may make in a burst.
	Limit int
	// Remaining is how many more requests would be admitted right now.
	Remaining int
	// RetryAfter is how long a rejected caller should wait before retrying.
	// It is zero when Allowed is true.
	RetryAfter time.Duration
	// ResetAfter is how long until the key's budget is fully restored.
	ResetAfter time.Duration
	// Delay is non-zero only for shaping limiters (the leaky bucket): the
	// request is admitted but should be held this long before it is served,
	// so that output leaves at a constant rate.
	Delay time.Duration
}

// Limiter decides whether a request identified by key may proceed.
type Limiter interface {
	Allow(key string) Decision
}

// Rate is "Limit events per Period", e.g. Rate{Limit: 100, Period: time.Minute}.
type Rate struct {
	Limit  int
	Period time.Duration
}

// PerSecond returns the rate as events per second.
func (r Rate) PerSecond() float64 {
	return float64(r.Limit) / r.Period.Seconds()
}

// Interval is the average gap between events at this rate.
func (r Rate) Interval() time.Duration {
	return r.Period / time.Duration(r.Limit)
}

func (r Rate) String() string { return fmt.Sprintf("%d/%s", r.Limit, r.Period) }

// ErrInvalidConfig is wrapped by every configuration validation error.
var ErrInvalidConfig = errors.New("invalid limiter config")

func (r Rate) validate() error {
	if r.Limit <= 0 {
		return fmt.Errorf("%w: limit must be positive, got %d", ErrInvalidConfig, r.Limit)
	}
	if r.Period <= 0 {
		return fmt.Errorf("%w: period must be positive, got %s", ErrInvalidConfig, r.Period)
	}
	if r.Interval() <= 0 {
		return fmt.Errorf("%w: rate %s is finer than 1ns per event", ErrInvalidConfig, r)
	}
	return nil
}

func validateBurst(burst int) error {
	if burst <= 0 {
		return fmt.Errorf("%w: burst must be positive, got %d", ErrInvalidConfig, burst)
	}
	return nil
}

// validateIdleTTL rejects an eviction TTL shorter than the time a key needs
// to return to its initial state. Evicting earlier would silently reset a
// client's budget and let it exceed the limit. A TTL of 0 disables eviction.
func validateIdleTTL(ttl, recovery time.Duration) error {
	if ttl < 0 {
		return fmt.Errorf("%w: idle TTL must not be negative, got %s", ErrInvalidConfig, ttl)
	}
	if ttl > 0 && ttl < recovery {
		return fmt.Errorf("%w: idle TTL %s is shorter than the %s a key needs to recover; evicting earlier would reset budgets",
			ErrInvalidConfig, ttl, recovery)
	}
	return nil
}

// options holds settings shared by every algorithm.
type options struct {
	clock   Clock
	idleTTL time.Duration
}

// Option customises a limiter.
type Option func(*options)

// WithClock injects the time source (defaults to SystemClock).
func WithClock(c Clock) Option { return func(o *options) { o.clock = c } }

// WithIdleTTL sets how long a key may go unused before its state is evicted.
// Eviction is what keeps memory bounded when keys are client IPs.
// Defaults to 10 minutes.
func WithIdleTTL(d time.Duration) Option { return func(o *options) { o.idleTTL = d } }

const defaultIdleTTL = 10 * time.Minute

func buildOptions(opts []Option) options {
	o := options{clock: SystemClock, idleTTL: defaultIdleTTL}
	for _, apply := range opts {
		apply(&o)
	}
	return o
}

// durationFromSeconds converts float seconds to a Duration, rounding up so a
// caller who waits exactly RetryAfter is never rejected again by rounding.
// A tolerance far below 1ns absorbs float noise (0.05s must be 50ms, not
// 50.000001ms).
func durationFromSeconds(s float64) time.Duration {
	const epsilonNanos = 1e-3
	if s <= 0 {
		return 0
	}
	return time.Duration(math.Ceil(s*float64(time.Second) - epsilonNanos))
}
