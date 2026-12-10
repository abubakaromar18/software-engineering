package dev.omar.payments.idempotency;

import java.time.Instant;
import java.util.Objects;

/**
 * What the server remembers about one idempotency key.
 *
 * <p>A record is created {@link Status#IN_PROGRESS} when a request claims the key, and moves to
 * {@link Status#COMPLETED} once the response is known. The {@code claimToken} identifies which
 * request owns an in-progress record; it acts as a fencing token so a slow request whose lease
 * was taken over cannot overwrite the new owner's result.
 */
public record IdempotencyRecord(
        ScopedKey key,
        RequestFingerprint fingerprint,
        Status status,
        String claimToken,
        StoredResponse response,
        Instant createdAt,
        Instant lockedUntil,
        Instant expiresAt) {

    public enum Status { IN_PROGRESS, COMPLETED }

    public IdempotencyRecord {
        Objects.requireNonNull(key, "key");
        Objects.requireNonNull(fingerprint, "fingerprint");
        Objects.requireNonNull(status, "status");
        Objects.requireNonNull(claimToken, "claimToken");
        Objects.requireNonNull(createdAt, "createdAt");
        Objects.requireNonNull(lockedUntil, "lockedUntil");
        Objects.requireNonNull(expiresAt, "expiresAt");
        if ((status == Status.COMPLETED) != (response != null)) {
            throw new IllegalArgumentException("A record has a response if and only if it is completed");
        }
    }

    /** A fresh claim on {@code key}, owned by {@code claimToken}. */
    public static IdempotencyRecord inProgress(
            ScopedKey key, RequestFingerprint fingerprint, String claimToken, Instant now, IdempotencyPolicy policy) {
        return new IdempotencyRecord(key, fingerprint, Status.IN_PROGRESS, claimToken, null,
                now, now.plus(policy.lockLease()), now.plus(policy.retention()));
    }

    public IdempotencyRecord complete(StoredResponse result) {
        Objects.requireNonNull(result, "result");
        return new IdempotencyRecord(key, fingerprint, Status.COMPLETED, claimToken, result,
                createdAt, lockedUntil, expiresAt);
    }

    public boolean isOwnedBy(String token) {
        return claimToken.equals(token);
    }

    public boolean isExpired(Instant now) {
        return !now.isBefore(expiresAt);
    }

    /** True for an in-progress record whose owner has held it past its lease (it probably died). */
    public boolean isAbandoned(Instant now) {
        return status == Status.IN_PROGRESS && !now.isBefore(lockedUntil);
    }

    /** Whether a new request may claim this key, replacing this record. */
    public boolean isReclaimable(Instant now) {
        return isExpired(now) || isAbandoned(now);
    }
}
