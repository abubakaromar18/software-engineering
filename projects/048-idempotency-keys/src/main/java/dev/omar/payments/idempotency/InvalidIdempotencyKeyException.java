package dev.omar.payments.idempotency;

/** Thrown when a client supplies an idempotency key that is blank, too long or malformed. */
public class InvalidIdempotencyKeyException extends IllegalArgumentException {

    private static final long serialVersionUID = 1L;

    public InvalidIdempotencyKeyException(String message) {
        super(message);
    }
}
