package dev.omar.payments.idempotency;

import java.time.Duration;

/**
 * Every way an idempotent request can end. Sealed, so callers handle each case with an
 * exhaustive {@code switch} and the compiler flags any case they forget.
 */
public sealed interface IdempotencyOutcome {

    /** First time this key was seen: the operation ran and this is its response. */
    record Executed(StoredResponse response) implements IdempotencyOutcome {}

    /** The key was already completed: this is the original response, and nothing ran. */
    record Replayed(StoredResponse response) implements IdempotencyOutcome {}

    /** Another request with this key is still running. The client should retry later. */
    record InProgress(Duration retryAfter) implements IdempotencyOutcome {}

    /** The key was used before for a different request. This is a client bug. */
    record KeyReused() implements IdempotencyOutcome {}
}
