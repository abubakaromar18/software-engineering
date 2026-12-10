package dev.omar.payments.payment;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import dev.omar.payments.payment.PaymentGateway.ChargeResult;
import org.junit.jupiter.api.Test;

class SimulatedPaymentGatewayTest {

    private final SimulatedPaymentGateway gateway = new SimulatedPaymentGateway();
    private final ChargeCommand command = new ChargeCommand(500, "EUR", "tok_visa", "");

    @Test
    void sameKeyReturnsTheOriginalChargeInsteadOfChargingAgain() {
        var first = gateway.charge(command, "key-1");
        var second = gateway.charge(command, "key-1");

        assertEquals(first, second);
        assertEquals(1, gateway.chargesMade());
    }

    @Test
    void differentKeysAreDifferentCharges() {
        var first = assertInstanceOf(ChargeResult.Approved.class, gateway.charge(command, "key-1"));
        var second = assertInstanceOf(ChargeResult.Approved.class, gateway.charge(command, "key-2"));

        assertNotEquals(first.chargeId(), second.chargeId());
        assertEquals(2, gateway.chargesMade());
    }

    @Test
    void injectedFailuresHappenThenClear() {
        gateway.failNextCalls(2);

        assertThrows(GatewayUnavailableException.class, () -> gateway.charge(command, "key-1"));
        assertThrows(GatewayUnavailableException.class, () -> gateway.charge(command, "key-1"));
        assertInstanceOf(ChargeResult.Approved.class, gateway.charge(command, "key-1"));
        assertEquals(1, gateway.chargesMade());
    }

    @Test
    void rejectsNegativeFailureCount() {
        assertThrows(IllegalArgumentException.class, () -> gateway.failNextCalls(-1));
    }
}
