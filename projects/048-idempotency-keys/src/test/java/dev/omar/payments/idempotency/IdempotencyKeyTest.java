package dev.omar.payments.idempotency;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

class IdempotencyKeyTest {

    @ParameterizedTest
    @ValueSource(strings = {"a", "3f1c2b9e-8d4a-4f7e-9a51-0c2d6e7f8a90", "order:42.retry_1"})
    void acceptsWellFormedKeys(String raw) {
        assertEquals(raw, new IdempotencyKey(raw).value());
    }

    @ParameterizedTest
    @ValueSource(strings = {"", "   ", "has space", "semi;colon", "emoji☃", "new\nline"})
    void rejectsMalformedKeys(String raw) {
        assertThrows(InvalidIdempotencyKeyException.class, () -> new IdempotencyKey(raw));
    }

    @Test
    void rejectsNull() {
        assertThrows(InvalidIdempotencyKeyException.class, () -> new IdempotencyKey(null));
    }

    @Test
    void enforcesMaximumLength() {
        new IdempotencyKey("k".repeat(IdempotencyKey.MAX_LENGTH));
        assertThrows(InvalidIdempotencyKeyException.class,
                () -> new IdempotencyKey("k".repeat(IdempotencyKey.MAX_LENGTH + 1)));
    }

    @Test
    void scopedKeysWithSameRawKeyButDifferentClientsAreDistinct() {
        assertNotEquals(ScopedKey.of("client-a", "order-1"), ScopedKey.of("client-b", "order-1"));
        assertEquals(ScopedKey.of("client-a", "order-1"), ScopedKey.of("client-a", "order-1"));
        assertEquals("client-a/order-1", ScopedKey.of("client-a", "order-1").asString());
    }

    @Test
    void scopeMustNotBeBlank() {
        assertThrows(IllegalArgumentException.class, () -> ScopedKey.of(" ", "order-1"));
    }
}
