package dev.omar.payments.idempotency;

import java.time.Instant;
import java.util.Optional;

/**
 * Persistence port for idempotency records.
 *
 * <p>The one operation that must be atomic is {@link #claim}: of N concurrent requests with the
 * same key, exactly one may win. In a relational database that is a unique constraint plus
 * {@code INSERT ... ON CONFLICT DO NOTHING}; in Redis it is {@code SET key value NX PX lease}.
 * Everything else is ordinary compare-and-set on the claim token.
 */
public interface IdempotencyStore {

    /** Outcome of trying to claim a key. */
    sealed interface ClaimResult {
        /** This request now owns the key and must execute the operation. */
        record Claimed(IdempotencyRecord record) implements ClaimResult {}

        /** Someone else owns (or already finished) this key. */
        record AlreadyExists(IdempotencyRecord existing) implements ClaimResult {}
    }

    /**
     * Atomically stores {@code candidate} unless a live record for the same key exists. A record
     * that is {@linkplain IdempotencyRecord#isReclaimable(Instant) reclaimable} at {@code now} does
     * not count as live and is replaced.
     */
    ClaimResult claim(IdempotencyRecord candidate, Instant now);

    /**
     * Marks the key completed with {@code response}, but only if {@code claimToken} still owns it.
     *
     * @return {@code false} if the claim was lost (lease expired and another request took over)
     */
    boolean complete(ScopedKey key, String claimToken, StoredResponse response);

    /**
     * Deletes an in-progress record owned by {@code claimToken}, so the next retry executes again.
     * Used when the operation failed in a way that should not be remembered.
     *
     * @return {@code false} if the record was not owned by this token
     */
    boolean release(ScopedKey key, String claimToken);

    Optional<IdempotencyRecord> find(ScopedKey key);

    /** Removes every expired record and returns how many were removed. */
    int purgeExpired(Instant now);
}
