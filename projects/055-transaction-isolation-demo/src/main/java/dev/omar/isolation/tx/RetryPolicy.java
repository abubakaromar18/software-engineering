package dev.omar.isolation.tx;

import java.time.Duration;
import java.util.random.RandomGenerator;

/** How often to retry, and how long to wait: exponential backoff with full jitter. */
public record RetryPolicy(int maxAttempts, Duration baseDelay, Duration maxDelay) {

    public RetryPolicy {
        if (maxAttempts < 1) {
            throw new IllegalArgumentException("maxAttempts must be at least 1");
        }
        if (!baseDelay.isPositive() || maxDelay.compareTo(baseDelay) < 0) {
            throw new IllegalArgumentException("need 0 < baseDelay <= maxDelay");
        }
    }

    /** Upper bound of the wait after the given failed attempt (1-based). */
    Duration ceiling(int failedAttempt) {
        int doublings = Math.min(failedAttempt - 1, 30); // keeps the shift far from overflow
        Duration exponential = baseDelay.multipliedBy(1L << doublings);
        return exponential.compareTo(maxDelay) < 0 ? exponential : maxDelay;
    }

    /**
     * A random wait between zero and the ceiling. Transactions that collided once would collide
     * again if they all waited the same time.
     */
    Duration delay(int failedAttempt, RandomGenerator random) {
        return Duration.ofNanos(random.nextLong(ceiling(failedAttempt).toNanos() + 1));
    }
}
