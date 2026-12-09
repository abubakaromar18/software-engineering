package limiter

import (
	"fmt"
	"strings"
)

// Algorithm names a rate-limiting algorithm, as used in configuration.
type Algorithm string

const (
	TokenBucketAlgorithm          Algorithm = "token-bucket"
	LeakyBucketAlgorithm          Algorithm = "leaky-bucket"
	SlidingWindowLogAlgorithm     Algorithm = "sliding-log"
	SlidingWindowCounterAlgorithm Algorithm = "sliding-counter"
)

// Algorithms lists every supported algorithm in a stable order.
var Algorithms = []Algorithm{
	TokenBucketAlgorithm,
	LeakyBucketAlgorithm,
	SlidingWindowLogAlgorithm,
	SlidingWindowCounterAlgorithm,
}

// Config selects and parameterises an algorithm. Burst is the bucket size
// for the bucket algorithms and is ignored by the window algorithms, whose
// burst is the window's Limit.
type Config struct {
	Algorithm Algorithm
	Rate      Rate
	Burst     int
}

// New builds the limiter described by cfg.
func New(cfg Config, opts ...Option) (Limiter, error) {
	switch cfg.Algorithm {
	case TokenBucketAlgorithm:
		return NewTokenBucket(cfg.Rate, cfg.Burst, opts...)
	case LeakyBucketAlgorithm:
		return NewLeakyBucket(cfg.Rate, cfg.Burst, opts...)
	case SlidingWindowLogAlgorithm:
		return NewSlidingWindowLog(cfg.Rate, opts...)
	case SlidingWindowCounterAlgorithm:
		return NewSlidingWindowCounter(cfg.Rate, opts...)
	default:
		names := make([]string, len(Algorithms))
		for i, a := range Algorithms {
			names[i] = string(a)
		}
		return nil, fmt.Errorf("%w: unknown algorithm %q (want one of %s)",
			ErrInvalidConfig, cfg.Algorithm, strings.Join(names, ", "))
	}
}
