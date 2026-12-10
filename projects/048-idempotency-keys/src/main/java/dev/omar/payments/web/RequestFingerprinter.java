package dev.omar.payments.web;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.omar.payments.idempotency.RequestFingerprint;
import java.io.UncheckedIOException;
import org.springframework.stereotype.Component;

/**
 * Fingerprints the <em>parsed</em> request rather than the raw bytes. Re-serialising a record
 * gives a canonical form (fixed field order, no insignificant whitespace), so a client library
 * that reorders JSON keys on retry is not mistaken for a different request.
 */
@Component
class RequestFingerprinter {

    private final ObjectMapper mapper;

    RequestFingerprinter(ObjectMapper mapper) {
        this.mapper = mapper;
    }

    RequestFingerprint fingerprint(String operation, Object parsedRequest) {
        try {
            return RequestFingerprint.of(operation, mapper.writeValueAsBytes(parsedRequest));
        } catch (JsonProcessingException e) {
            throw new UncheckedIOException("Could not canonicalise request for fingerprinting", e);
        }
    }
}
