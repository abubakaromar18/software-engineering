package dev.omar.payments.idempotency;

import java.time.Duration;
import java.util.Objects;

/**
 * Timing rules for idempotency records.
 *
 * @param retention how long a key is remembered after it is first used. After this, the same key
 *     is treated as brand new. Stripe uses 24 hours.
 * @param lockLease how long a request may hold a key "in progress" before another request is
 *     allowed to take it over. This recovers keys whose owner crashed mid-flight; it must be
 *     longer than the slowest legitimate execution or two executions can overlap.
 */
public record IdempotencyPolicy(Duration retention, Duration lockLease) {

    public IdempotencyPolicy {
        Objects.requireNonNull(retention, "retention");
        Objects.requireNonNull(lockLease, "lockLease");
        if (retention.isNegative() || retention.isZero()) {
            throw new IllegalArgumentException("retention must be positive");
        }
        if (lockLease.isNegative() || lockLease.isZero()) {
            throw new IllegalArgumentException("lockLease must be positive");
        }
        if (lockLease.compareTo(retention) > 0) {
            throw new IllegalArgumentException("lockLease must not exceed retention");
        }
    }

    public static IdempotencyPolicy defaults() {
        return new IdempotencyPolicy(Duration.ofHours(24), Duration.ofSeconds(30));
    }
}
