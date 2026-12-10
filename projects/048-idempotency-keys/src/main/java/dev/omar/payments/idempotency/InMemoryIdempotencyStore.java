package dev.omar.payments.idempotency;

import java.time.Instant;
import java.util.Optional;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ConcurrentMap;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

/**
 * A thread-safe, single-node store. {@link ConcurrentHashMap#compute} runs the remapping function
 * atomically per key, which gives us the same "exactly one winner" guarantee a unique index gives
 * a database. It is fine for one instance; a horizontally scaled service needs a shared store.
 */
public final class InMemoryIdempotencyStore implements IdempotencyStore {

    private final ConcurrentMap<ScopedKey, IdempotencyRecord> records = new ConcurrentHashMap<>();

    @Override
    public ClaimResult claim(IdempotencyRecord candidate, Instant now) {
        AtomicReference<ClaimResult> result = new AtomicReference<>();
        records.compute(candidate.key(), (key, existing) -> {
            if (existing == null || existing.isReclaimable(now)) {
                result.set(new ClaimResult.Claimed(candidate));
                return candidate;
            }
            result.set(new ClaimResult.AlreadyExists(existing));
            return existing;
        });
        return result.get();
    }

    @Override
    public boolean complete(ScopedKey key, String claimToken, StoredResponse response) {
        AtomicBoolean completed = new AtomicBoolean(false);
        records.computeIfPresent(key, (k, existing) -> {
            if (existing.status() != IdempotencyRecord.Status.IN_PROGRESS || !existing.isOwnedBy(claimToken)) {
                return existing;
            }
            completed.set(true);
            return existing.complete(response);
        });
        return completed.get();
    }

    @Override
    public boolean release(ScopedKey key, String claimToken) {
        AtomicBoolean released = new AtomicBoolean(false);
        records.computeIfPresent(key, (k, existing) -> {
            if (existing.status() == IdempotencyRecord.Status.IN_PROGRESS && existing.isOwnedBy(claimToken)) {
                released.set(true);
                return null; // returning null removes the mapping
            }
            return existing;
        });
        return released.get();
    }

    @Override
    public Optional<IdempotencyRecord> find(ScopedKey key) {
        return Optional.ofNullable(records.get(key));
    }

    @Override
    public int purgeExpired(Instant now) {
        int removed = 0;
        for (var entry : records.entrySet()) {
            // Conditional remove: a record re-claimed since we read it is left alone.
            if (entry.getValue().isExpired(now) && records.remove(entry.getKey(), entry.getValue())) {
                removed++;
            }
        }
        return removed;
    }

    public int size() {
        return records.size();
    }
}
