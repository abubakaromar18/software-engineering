package dev.omar.payments.idempotency;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.nio.charset.StandardCharsets;
import org.junit.jupiter.api.Test;

class RequestFingerprintTest {

    private static byte[] utf8(String s) {
        return s.getBytes(StandardCharsets.UTF_8);
    }

    @Test
    void sameOperationAndPayloadGiveSameFingerprint() {
        assertEquals(
                RequestFingerprint.of("POST /payments", utf8("{\"amount\":100}")),
                RequestFingerprint.of("POST /payments", utf8("{\"amount\":100}")));
    }

    @Test
    void differentPayloadGivesDifferentFingerprint() {
        assertNotEquals(
                RequestFingerprint.of("POST /payments", utf8("{\"amount\":100}")),
                RequestFingerprint.of("POST /payments", utf8("{\"amount\":101}")));
    }

    @Test
    void differentOperationGivesDifferentFingerprint() {
        assertNotEquals(
                RequestFingerprint.of("POST /payments", utf8("{}")),
                RequestFingerprint.of("POST /refunds", utf8("{}")));
    }

    @Test
    void operationAndPayloadBoundaryIsUnambiguous() {
        assertNotEquals(
                RequestFingerprint.of("ab", utf8("c")),
                RequestFingerprint.of("a", utf8("bc")));
    }

    @Test
    void matchesKnownSha256Vector() {
        // SHA-256 of the bytes 'x', 0x00. Pinning one vector guards against an accidental change
        // of algorithm or encoding, which would make every stored fingerprint mismatch on retry.
        assertEquals("14f825b2bbc32dd8d196367fa8776873069c12a8954d8da7513aa7704ddd09eb",
                RequestFingerprint.of("x", new byte[0]).sha256Hex());
    }

    @Test
    void rejectsMalformedDigest() {
        assertThrows(IllegalArgumentException.class, () -> new RequestFingerprint("abc"));
    }
}
