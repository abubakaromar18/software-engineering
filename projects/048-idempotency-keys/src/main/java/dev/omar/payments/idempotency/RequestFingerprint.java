package dev.omar.payments.idempotency;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.HexFormat;
import java.util.Objects;

/**
 * A SHA-256 digest of "what was asked for": the operation name plus a canonical payload.
 *
 * <p>Storing the fingerprint alongside the key lets the server detect a client bug where the same
 * key is reused for a <em>different</em> request. Replaying the old response in that case would
 * silently lie to the caller, so it is rejected instead.
 */
public record RequestFingerprint(String sha256Hex) {

    public RequestFingerprint {
        Objects.requireNonNull(sha256Hex, "sha256Hex");
        if (sha256Hex.length() != 64) {
            throw new IllegalArgumentException("Expected a 64-character SHA-256 hex digest");
        }
    }

    /**
     * Fingerprints an operation and its payload. The payload should already be canonical (for
     * example, a parsed request object re-serialised), so that insignificant differences such as
     * whitespace or JSON key order do not count as a different request.
     */
    public static RequestFingerprint of(String operation, byte[] canonicalPayload) {
        Objects.requireNonNull(operation, "operation");
        Objects.requireNonNull(canonicalPayload, "canonicalPayload");
        MessageDigest digest = sha256();
        digest.update(operation.getBytes(StandardCharsets.UTF_8));
        digest.update((byte) 0); // separator: ("ab", "c") must not collide with ("a", "bc")
        digest.update(canonicalPayload);
        return new RequestFingerprint(HexFormat.of().formatHex(digest.digest()));
    }

    private static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException e) {
            // Every compliant JRE must provide SHA-256, so this is a broken runtime, not a user error.
            throw new IllegalStateException("SHA-256 not available", e);
        }
    }
}
