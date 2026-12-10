package dev.omar.payments.idempotency;

import java.util.Objects;

/**
 * An idempotency key namespaced by the client that sent it.
 *
 * <p>Keys are only unique per client: two tenants who both happen to send {@code "order-1"}
 * must never see each other's stored responses. In a real system the scope would be the
 * authenticated principal or API-key id, never something the caller can freely choose.
 */
public record ScopedKey(String scope, IdempotencyKey key) {

    public ScopedKey {
        if (scope == null || scope.isBlank()) {
            throw new IllegalArgumentException("Scope must not be blank");
        }
        Objects.requireNonNull(key, "key");
    }

    public static ScopedKey of(String scope, String rawKey) {
        return new ScopedKey(scope, new IdempotencyKey(rawKey));
    }

    /** Stable single-string form, used when the key has to be passed to a downstream system. */
    public String asString() {
        return scope + "/" + key.value();
    }
}
