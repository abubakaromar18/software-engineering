package dev.omar.payments.web;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.omar.payments.idempotency.IdempotencyOutcome;
import dev.omar.payments.idempotency.IdempotencyService;
import dev.omar.payments.idempotency.RequestFingerprint;
import dev.omar.payments.idempotency.ScopedKey;
import dev.omar.payments.idempotency.StoredResponse;
import dev.omar.payments.payment.GatewayUnavailableException;
import dev.omar.payments.payment.Payment;
import dev.omar.payments.payment.PaymentService;
import jakarta.validation.Valid;
import java.io.UncheckedIOException;
import java.net.URI;
import java.util.Map;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ProblemDetail;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

/**
 * {@code POST /payments} is safe to retry: send the same {@code Idempotency-Key} and you get the
 * original response back, and the card is charged at most once.
 *
 * <p>Request validation happens <em>before</em> the key is claimed, so a malformed request never
 * burns a key: the client can fix the body and retry with the same key.
 */
@RestController
@RequestMapping("/payments")
class PaymentController {

    static final String IDEMPOTENCY_KEY = "Idempotency-Key";
    static final String CLIENT_ID = "X-Client-Id";
    static final String REPLAYED = "Idempotent-Replayed";

    private static final String CREATE_OPERATION = "POST /payments";

    private final IdempotencyService idempotency;
    private final PaymentService payments;
    private final RequestFingerprinter fingerprinter;
    private final ObjectMapper mapper;

    PaymentController(
            IdempotencyService idempotency,
            PaymentService payments,
            RequestFingerprinter fingerprinter,
            ObjectMapper mapper) {
        this.idempotency = idempotency;
        this.payments = payments;
        this.fingerprinter = fingerprinter;
        this.mapper = mapper;
    }

    /**
     * @param clientId stands in for the authenticated caller. In production this comes from the
     *     API key or token, never from a header the client controls.
     */
    @PostMapping(consumes = MediaType.APPLICATION_JSON_VALUE)
    ResponseEntity<String> create(
            @RequestHeader(IDEMPOTENCY_KEY) String idempotencyKey,
            @RequestHeader(CLIENT_ID) String clientId,
            @Valid @RequestBody PaymentRequest request) {
        ScopedKey key = ScopedKey.of(clientId, idempotencyKey);
        RequestFingerprint fingerprint = fingerprinter.fingerprint(CREATE_OPERATION, request);

        IdempotencyOutcome outcome = idempotency.execute(key, fingerprint, () -> charge(request, key));

        return switch (outcome) {
            case IdempotencyOutcome.Executed(var response) -> toEntity(response, false);
            case IdempotencyOutcome.Replayed(var response) -> toEntity(response, true);
            case IdempotencyOutcome.InProgress(var retryAfter) ->
                    throw new IdempotencyConflictException.InProgress(retryAfter);
            case IdempotencyOutcome.KeyReused() -> throw new IdempotencyConflictException.KeyReused();
        };
    }

    @GetMapping("/{id}")
    PaymentResponse get(@PathVariable String id) {
        return payments.find(id)
                .map(PaymentResponse::from)
                .orElseThrow(() -> new PaymentNotFoundException(id));
    }

    /**
     * The operation guarded by the key. It returns a complete HTTP response (status, headers,
     * body) because that is exactly what has to be replayed later.
     */
    private StoredResponse charge(PaymentRequest request, ScopedKey key) {
        try {
            Payment payment = payments.pay(request.toCommand(), key.asString());
            String body = json(PaymentResponse.from(payment));
            if (payment.succeeded()) {
                return new StoredResponse(HttpStatus.CREATED.value(), body, Map.of(
                        HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE,
                        HttpHeaders.LOCATION, "/payments/" + payment.id()));
            }
            // A decline is a definite business outcome, so it is stored and replayed like a success.
            return new StoredResponse(HttpStatus.PAYMENT_REQUIRED.value(), body,
                    Map.of(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE));
        } catch (GatewayUnavailableException e) {
            // 5xx: IdempotencyService releases the key so the retry gets a real second attempt.
            ProblemDetail problem = ProblemDetail.forStatusAndDetail(
                    HttpStatus.SERVICE_UNAVAILABLE, "Payment processor unavailable; retry with the same Idempotency-Key.");
            problem.setTitle("Payment processor unavailable");
            problem.setType(URI.create("urn:problem:payment-processor-unavailable"));
            return new StoredResponse(HttpStatus.SERVICE_UNAVAILABLE.value(), json(problem), Map.of(
                    HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_PROBLEM_JSON_VALUE,
                    HttpHeaders.RETRY_AFTER, "1"));
        }
    }

    private static ResponseEntity<String> toEntity(StoredResponse response, boolean replayed) {
        ResponseEntity.BodyBuilder builder = ResponseEntity.status(response.status());
        response.headers().forEach((name, value) -> builder.header(name, value));
        if (replayed) {
            builder.header(REPLAYED, "true");
        }
        return builder.body(response.body());
    }

    private String json(Object value) {
        try {
            return mapper.writeValueAsString(value);
        } catch (JsonProcessingException e) {
            throw new UncheckedIOException("Could not serialise response", e);
        }
    }
}
