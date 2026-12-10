package dev.omar.payments.payment;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.payments.testsupport.MutableClock;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;

class PaymentServiceTest {

    private final MutableClock clock = MutableClock.startingAt("2026-03-01T12:00:00Z");
    private final SimulatedPaymentGateway gateway = new SimulatedPaymentGateway();
    private final InMemoryPaymentRepository repository = new InMemoryPaymentRepository();
    private final AtomicInteger ids = new AtomicInteger();
    private final PaymentService service =
            new PaymentService(gateway, repository, clock, () -> "pay_" + ids.incrementAndGet());

    private static ChargeCommand charge(String token) {
        return new ChargeCommand(1999, "USD", token, "Coffee beans");
    }

    @Test
    void approvedChargeIsRecordedAsSucceeded() {
        Payment payment = service.pay(charge("tok_visa"), "k1");

        assertEquals("pay_1", payment.id());
        assertEquals(Payment.PaymentStatus.SUCCEEDED, payment.status());
        assertEquals("ch_000001", payment.gatewayChargeId());
        assertEquals(clock.instant(), payment.createdAt());
        assertEquals(payment, service.find("pay_1").orElseThrow());
        assertEquals(1, gateway.chargesMade());
    }

    @Test
    void declineIsARecordedOutcomeNotAnException() {
        Payment payment = service.pay(charge(SimulatedPaymentGateway.DECLINED_TOKEN), "k1");

        assertEquals(Payment.PaymentStatus.DECLINED, payment.status());
        assertEquals("card_declined", payment.declineReason());
        assertNull(payment.gatewayChargeId());
        assertEquals(0, gateway.chargesMade());
        assertEquals(1, repository.count());
    }

    @Test
    void unavailableProcessorRecordsNothing() {
        assertThrows(GatewayUnavailableException.class,
                () -> service.pay(charge(SimulatedPaymentGateway.UNAVAILABLE_TOKEN), "k1"));
        assertEquals(0, repository.count());
    }

    @Test
    void unknownPaymentIsEmpty() {
        assertTrue(service.find("pay_missing").isEmpty());
    }

    @Test
    void commandRejectsInvalidInput() {
        assertThrows(IllegalArgumentException.class, () -> new ChargeCommand(0, "USD", "tok", ""));
        assertThrows(IllegalArgumentException.class, () -> new ChargeCommand(100, "usd", "tok", ""));
        assertThrows(IllegalArgumentException.class, () -> new ChargeCommand(100, "USD", " ", ""));
        assertEquals("", new ChargeCommand(100, "USD", "tok", null).description());
    }
}
