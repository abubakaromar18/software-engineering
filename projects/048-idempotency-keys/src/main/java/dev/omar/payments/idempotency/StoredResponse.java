package dev.omar.payments.idempotency;

import java.util.Map;
import java.util.Objects;

/**
 * The exact HTTP response produced by the first execution, kept so retries get it back
 * byte-for-byte. It is transport-shaped on purpose: the idempotency layer does not need to know
 * what a payment is, only what to send back.
 */
public record StoredResponse(int status, String body, Map<String, String> headers) {

    public StoredResponse {
        if (status < 100 || status > 599) {
            throw new IllegalArgumentException("Not an HTTP status: " + status);
        }
        Objects.requireNonNull(body, "body");
        headers = Map.copyOf(headers);
    }

    /**
     * 5xx responses describe a transient server-side condition, not the result of the operation,
     * so they must not be cached: the client is expected to retry and deserves a real attempt.
     */
    public boolean isServerError() {
        return status >= 500;
    }
}
