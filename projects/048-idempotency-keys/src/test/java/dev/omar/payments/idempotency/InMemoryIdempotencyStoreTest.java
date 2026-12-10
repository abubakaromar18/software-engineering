package dev.omar.payments.idempotency;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.payments.idempotency.IdempotencyStore.ClaimResult;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.util.Map;
import org.junit.jupiter.api.Test;

class InMemoryIdempotencyStoreTest {

    private static final Instant T0 = Instant.parse("2026-01-01T00:00:00Z");
    private static final IdempotencyPolicy POLICY = new IdempotencyPolicy(Duration.ofHours(1), Duration.ofSeconds(10));
    private static final ScopedKey KEY = ScopedKey.of("client", "key-1");
    private static final RequestFingerprint FP =
            RequestFingerprint.of("op", "{}".getBytes(StandardCharsets.UTF_8));
    private static final StoredResponse OK = new StoredResponse(201, "{}", Map.of());

    private final InMemoryIdempotencyStore store = new InMemoryIdempotencyStore();

    private IdempotencyRecord candidate(String token, Instant at) {
        return IdempotencyRecord.inProgress(KEY, FP, token, at, POLICY);
    }

    @Test
    void firstClaimWinsAndSecondSeesTheExistingRecord() {
        assertInstanceOf(ClaimResult.Claimed.class, store.claim(candidate("a", T0), T0));

        var second = store.claim(candidate("b", T0), T0);
        var existing = assertInstanceOf(ClaimResult.AlreadyExists.class, second).existing();
        assertTrue(existing.isOwnedBy("a"));
    }

    @Test
    void onlyTheOwnerCanComplete() {
        store.claim(candidate("a", T0), T0);

        assertFalse(store.complete(KEY, "intruder", OK));
        assertTrue(store.complete(KEY, "a", OK));
        assertEquals(IdempotencyRecord.Status.COMPLETED, store.find(KEY).orElseThrow().status());
        assertSame(OK, store.find(KEY).orElseThrow().response());
    }

    @Test
    void completedRecordCannotBeCompletedOrReleasedAgain() {
        store.claim(candidate("a", T0), T0);
        store.complete(KEY, "a", OK);

        assertFalse(store.complete(KEY, "a", new StoredResponse(200, "other", Map.of())));
        assertFalse(store.release(KEY, "a"));
        assertSame(OK, store.find(KEY).orElseThrow().response());
    }

    @Test
    void releaseRemovesTheClaimSoTheKeyCanBeClaimedAgain() {
        store.claim(candidate("a", T0), T0);

        assertFalse(store.release(KEY, "intruder"));
        assertTrue(store.release(KEY, "a"));
        assertTrue(store.find(KEY).isEmpty());
        assertInstanceOf(ClaimResult.Claimed.class, store.claim(candidate("b", T0), T0));
    }

    @Test
    void abandonedClaimCanBeTakenOverAfterItsLease() {
        store.claim(candidate("a", T0), T0);
        Instant beforeLeaseEnds = T0.plusSeconds(9);
        Instant leaseEnded = T0.plusSeconds(10);

        assertInstanceOf(ClaimResult.AlreadyExists.class, store.claim(candidate("b", beforeLeaseEnds), beforeLeaseEnds));
        assertInstanceOf(ClaimResult.Claimed.class, store.claim(candidate("c", leaseEnded), leaseEnded));

        // Fencing: the original owner woke up too late and must not overwrite the new owner.
        assertFalse(store.complete(KEY, "a", OK));
        assertTrue(store.complete(KEY, "c", OK));
    }

    @Test
    void completedRecordIsNotTakenOverWhenTheLeasePasses() {
        store.claim(candidate("a", T0), T0);
        store.complete(KEY, "a", OK);
        Instant later = T0.plus(Duration.ofMinutes(30));

        assertInstanceOf(ClaimResult.AlreadyExists.class, store.claim(candidate("b", later), later));
    }

    @Test
    void expiredRecordIsReplacedOnClaim() {
        store.claim(candidate("a", T0), T0);
        store.complete(KEY, "a", OK);
        Instant expired = T0.plus(POLICY.retention());

        assertInstanceOf(ClaimResult.Claimed.class, store.claim(candidate("b", expired), expired));
    }

    @Test
    void purgeRemovesOnlyExpiredRecords() {
        store.claim(candidate("a", T0), T0);
        var laterKey = ScopedKey.of("client", "key-2");
        Instant thirtyMinutesIn = T0.plus(Duration.ofMinutes(30));
        store.claim(IdempotencyRecord.inProgress(laterKey, FP, "b", thirtyMinutesIn, POLICY), thirtyMinutesIn);

        int removed = store.purgeExpired(T0.plus(Duration.ofMinutes(61)));

        assertEquals(1, removed);
        assertTrue(store.find(KEY).isEmpty());
        assertTrue(store.find(laterKey).isPresent());
    }
}
