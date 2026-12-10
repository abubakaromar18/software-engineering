package dev.omar.payments.payment;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertThrows;

import dev.omar.payments.idempotency.IdempotencyOutcome;
import dev.omar.payments.idempotency.IdempotencyPolicy;
import dev.omar.payments.idempotency.IdempotencyService;
import dev.omar.payments.idempotency.InMemoryIdempotencyStore;
import dev.omar.payments.idempotency.RequestFingerprint;
import dev.omar.payments.idempotency.ScopedKey;
import dev.omar.payments.idempotency.StoredResponse;
import dev.omar.payments.testsupport.MutableClock;
import java.nio.charset.StandardCharsets;
import java.util.Map;
import java.util.function.Supplier;
import org.junit.jupiter.api.Test;

/**
 * The failure stories that motivate idempotency keys, played end to end through the real
 * idempotency layer and payment service (no HTTP). The assertion that matters in each one is
 * how many times money moved.
 */
class RetryScenariosTest {

    private final MutableClock clock = MutableClock.startingAt("2026-03-01T12:00:00Z");
    private final SimulatedPaymentGateway gateway = new SimulatedPaymentGateway();
    private final PaymentService payments = new PaymentService(gateway, new InMemoryPaymentRepository(), clock);
    private final IdempotencyService idempotency =
            new IdempotencyService(new InMemoryIdempotencyStore(), IdempotencyPolicy.defaults(), clock);

    private final ScopedKey key = ScopedKey.of("shop-42", "checkout-7f3a");
    private final ChargeCommand command = new ChargeCommand(4200, "USD", "tok_visa", "Order #7");
    private final RequestFingerprint fingerprint =
            RequestFingerprint.of("POST /payments", "4200|USD|tok_visa".getBytes(StandardCharsets.UTF_8));

    /** What the controller does: run the payment and turn the outcome into an HTTP response. */
    private Supplier<StoredResponse> payOperation() {
        return () -> {
            try {
                Payment payment = payments.pay(command, key.asString());
                return new StoredResponse(201, payment.id(), Map.of());
            } catch (GatewayUnavailableException e) {
                return new StoredResponse(503, "unavailable", Map.of());
            }
        };
    }

    @Test
    void responseLostOnTheWayBackToTheClient() {
        // The server charged and stored the response, but the client's connection dropped, so the
        // client retries. Without the key this is the classic double charge.
        var first = idempotency.execute(key, fingerprint, payOperation());
        var retry = idempotency.execute(key, fingerprint, payOperation());

        var original = assertInstanceOf(IdempotencyOutcome.Executed.class, first).response();
        assertSame(original, assertInstanceOf(IdempotencyOutcome.Replayed.class, retry).response());
        assertEquals(1, gateway.chargesMade());
    }

    @Test
    void processorTimeoutThenSuccessfulRetry() {
        gateway.failNextCalls(1);

        var first = idempotency.execute(key, fingerprint, payOperation());
        assertEquals(503, assertInstanceOf(IdempotencyOutcome.Executed.class, first).response().status());

        var retry = idempotency.execute(key, fingerprint, payOperation());
        assertEquals(201, assertInstanceOf(IdempotencyOutcome.Executed.class, retry).response().status());
        assertEquals(1, gateway.chargesMade());
    }

    @Test
    void serverCrashAfterChargingButBeforeStoringTheResponse() {
        // The processor charged the card, then this service blew up before saving anything. The
        // key is released, the retry runs the operation again, and the processor's own
        // idempotency (we forward the same key) turns the second charge into a lookup.
        Supplier<StoredResponse> chargeThenCrash = () -> {
            payments.pay(command, key.asString());
            throw new IllegalStateException("process killed before response was stored");
        };
        assertThrows(IllegalStateException.class, () -> idempotency.execute(key, fingerprint, chargeThenCrash));

        var retry = idempotency.execute(key, fingerprint, payOperation());

        assertEquals(201, assertInstanceOf(IdempotencyOutcome.Executed.class, retry).response().status());
        assertEquals(1, gateway.chargesMade(), "end-to-end idempotency: the card is charged once");
    }

    @Test
    void withoutAKeyEveryRetryIsANewCharge() {
        // The control experiment: the same retry pattern with a fresh key each time.
        idempotency.execute(ScopedKey.of("shop-42", "a"), fingerprint, () -> {
            payments.pay(command, "a");
            return new StoredResponse(201, "", Map.of());
        });
        idempotency.execute(ScopedKey.of("shop-42", "b"), fingerprint, () -> {
            payments.pay(command, "b");
            return new StoredResponse(201, "", Map.of());
        });

        assertEquals(2, gateway.chargesMade());
    }
}
