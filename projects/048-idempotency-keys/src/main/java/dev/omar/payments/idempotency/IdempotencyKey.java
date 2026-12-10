package dev.omar.payments.idempotency;

import java.util.regex.Pattern;

/**
 * A client-chosen token that identifies one logical operation across any number of retries.
 *
 * <p>Clients should generate a fresh, high-entropy value (a UUIDv4 is ideal) per logical
 * operation and reuse it verbatim on every retry of that operation. The allowed alphabet is
 * deliberately narrow so keys are safe to log, store and echo back in headers.
 */
public record IdempotencyKey(String value) {

    public static final int MAX_LENGTH = 255;

    private static final Pattern ALLOWED = Pattern.compile("[A-Za-z0-9._:-]+");

    public IdempotencyKey {
        if (value == null || value.isBlank()) {
            throw new InvalidIdempotencyKeyException("Idempotency key must not be blank");
        }
        if (value.length() > MAX_LENGTH) {
            throw new InvalidIdempotencyKeyException(
                    "Idempotency key must be at most " + MAX_LENGTH + " characters");
        }
        if (!ALLOWED.matcher(value).matches()) {
            throw new InvalidIdempotencyKeyException(
                    "Idempotency key may only contain letters, digits, '.', '_', ':' and '-'");
        }
    }

    @Override
    public String toString() {
        return value;
    }
}
