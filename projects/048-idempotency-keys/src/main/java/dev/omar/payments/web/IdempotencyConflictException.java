package dev.omar.payments.web;

import java.time.Duration;

/** Translates the non-success idempotency outcomes into exceptions the web layer maps to HTTP. */
sealed class IdempotencyConflictException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    IdempotencyConflictException(String message) {
        super(message);
    }

    /** 409: an earlier request with this key is still running. */
    static final class InProgress extends IdempotencyConflictException {

        private static final long serialVersionUID = 1L;

        private final Duration retryAfter;

        InProgress(Duration retryAfter) {
            super("A request with this Idempotency-Key is already being processed. Retry shortly.");
            this.retryAfter = retryAfter;
        }

        Duration retryAfter() {
            return retryAfter;
        }
    }

    /** 422: the key was already used with a different request body. */
    static final class KeyReused extends IdempotencyConflictException {

        private static final long serialVersionUID = 1L;

        KeyReused() {
            super("This Idempotency-Key was already used with a different request. Use a new key for a new payment.");
        }
    }
}
