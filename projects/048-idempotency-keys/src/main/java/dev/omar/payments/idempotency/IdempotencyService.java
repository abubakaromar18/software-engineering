package dev.omar.payments.idempotency;

import java.lang.System.Logger;
import java.lang.System.Logger.Level;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.util.Objects;
import java.util.UUID;
import java.util.function.Supplier;

/**
 * Runs an operation at most once per idempotency key and replays its response on retries.
 *
 * <p>The algorithm, per request:
 * <ol>
 *   <li><b>Claim</b> the key atomically. Losing the race means someone else owns it.</li>
 *   <li>If someone else owns it: a different fingerprint is a {@link IdempotencyOutcome.KeyReused
 *       client bug}; a completed record is {@link IdempotencyOutcome.Replayed replayed}; an
 *       in-flight one is reported as {@link IdempotencyOutcome.InProgress in progress}. Waiting
 *       for it inside the request would tie up a server thread for an unknown time.</li>
 *   <li>If we own it: run the operation, then <b>complete</b> the record with the response. If
 *       the operation threw or returned a 5xx, <b>release</b> the key instead so the client's
 *       retry gets a genuine second attempt.</li>
 * </ol>
 *
 * <p>This class knows nothing about HTTP frameworks or payments, which keeps it unit-testable and
 * reusable for any endpoint.
 */
public final class IdempotencyService {

    private static final Logger LOG = System.getLogger(IdempotencyService.class.getName());
    private static final Duration MIN_RETRY_AFTER = Duration.ofSeconds(1);
    private static final Duration MAX_RETRY_AFTER = Duration.ofSeconds(5);

    private final IdempotencyStore store;
    private final IdempotencyPolicy policy;
    private final Clock clock;
    private final Supplier<String> claimTokens;

    public IdempotencyService(IdempotencyStore store, IdempotencyPolicy policy, Clock clock) {
        this(store, policy, clock, () -> UUID.randomUUID().toString());
    }

    public IdempotencyService(
            IdempotencyStore store, IdempotencyPolicy policy, Clock clock, Supplier<String> claimTokens) {
        this.store = Objects.requireNonNull(store, "store");
        this.policy = Objects.requireNonNull(policy, "policy");
        this.clock = Objects.requireNonNull(clock, "clock");
        this.claimTokens = Objects.requireNonNull(claimTokens, "claimTokens");
    }

    public IdempotencyOutcome execute(
            ScopedKey key, RequestFingerprint fingerprint, Supplier<StoredResponse> operation) {
        Objects.requireNonNull(operation, "operation");
        Instant now = clock.instant();
        String token = claimTokens.get();
        var candidate = IdempotencyRecord.inProgress(key, fingerprint, token, now, policy);

        return switch (store.claim(candidate, now)) {
            case IdempotencyStore.ClaimResult.Claimed claimed -> runAsOwner(key, token, operation);
            case IdempotencyStore.ClaimResult.AlreadyExists(var existing) -> resolve(existing, fingerprint, now);
        };
    }

    private IdempotencyOutcome resolve(IdempotencyRecord existing, RequestFingerprint fingerprint, Instant now) {
        // Check the fingerprint first: even an in-flight request must not be "joined" by a
        // different payload under the same key.
        if (!existing.fingerprint().equals(fingerprint)) {
            return new IdempotencyOutcome.KeyReused();
        }
        return switch (existing.status()) {
            case COMPLETED -> new IdempotencyOutcome.Replayed(existing.response());
            case IN_PROGRESS -> new IdempotencyOutcome.InProgress(retryAfter(existing, now));
        };
    }

    private IdempotencyOutcome runAsOwner(ScopedKey key, String token, Supplier<StoredResponse> operation) {
        StoredResponse response;
        try {
            response = operation.get();
        } catch (RuntimeException | Error e) {
            // We do not know whether the side effect happened. Forget the attempt so the client
            // can retry; downstream idempotency (see PaymentGateway) prevents a double effect.
            store.release(key, token);
            throw e;
        }
        if (response.isServerError()) {
            store.release(key, token);
            return new IdempotencyOutcome.Executed(response);
        }
        if (!store.complete(key, token, response)) {
            // Our lease ran out and another request took the key over. Their result wins; ours
            // is still a true answer for this caller, so return it rather than failing.
            LOG.log(Level.WARNING, "Lost idempotency claim for {0} before completing; lease too short?", key.asString());
        }
        return new IdempotencyOutcome.Executed(response);
    }

    /**
     * A hint for the client. Most in-flight requests finish quickly, so we suggest a short wait,
     * never longer than the time left on the owner's lease (after which the key can be taken over).
     */
    private static Duration retryAfter(IdempotencyRecord inFlight, Instant now) {
        Duration untilLeaseEnds = Duration.between(now, inFlight.lockedUntil());
        if (untilLeaseEnds.compareTo(MIN_RETRY_AFTER) < 0) {
            return MIN_RETRY_AFTER;
        }
        return untilLeaseEnds.compareTo(MAX_RETRY_AFTER) > 0 ? MAX_RETRY_AFTER : untilLeaseEnds;
    }
}
