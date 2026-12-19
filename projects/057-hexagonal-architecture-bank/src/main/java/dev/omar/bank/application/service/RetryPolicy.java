package dev.omar.bank.application.service;

import java.time.Duration;
import java.util.Objects;
import java.util.concurrent.ThreadLocalRandom;

/**
 * How hard to retry a unit of work that lost an optimistic-lock race: up to {@code maxAttempts}
 * tries, sleeping a random "full jitter" delay in {@code [0, min(maxBackoff, baseBackoff * 2^n))}
 * between them so colliding writers stop retrying in lockstep.
 */
public record RetryPolicy(int maxAttempts, Duration baseBackoff, Duration maxBackoff) {

    public static final RetryPolicy DEFAULT = new RetryPolicy(10, Duration.ofMillis(2), Duration.ofMillis(100));

    public RetryPolicy {
        Objects.requireNonNull(baseBackoff, "baseBackoff");
        Objects.requireNonNull(maxBackoff, "maxBackoff");
        if (maxAttempts < 1) {
            throw new IllegalArgumentException("maxAttempts must be at least 1");
        }
        if (baseBackoff.isNegative() || maxBackoff.compareTo(baseBackoff) < 0) {
            throw new IllegalArgumentException("need 0 <= baseBackoff <= maxBackoff");
        }
    }

    /** Delay before attempt {@code failedAttempts + 1}. */
    Duration backoffAfter(int failedAttempts) {
        long base = baseBackoff.toNanos();
        if (base == 0) {
            return Duration.ZERO;
        }
        long ceiling = Math.min(maxBackoff.toNanos(), base << Math.min(failedAttempts, 20));
        return Duration.ofNanos(ThreadLocalRandom.current().nextLong(ceiling + 1));
    }
}
