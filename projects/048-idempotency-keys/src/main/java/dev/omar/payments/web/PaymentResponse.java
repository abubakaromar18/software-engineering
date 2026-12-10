package dev.omar.payments.web;

import com.fasterxml.jackson.annotation.JsonInclude;
import dev.omar.payments.payment.Payment;
import java.time.Instant;
import java.util.Locale;

/** Wire format of a payment resource. */
@JsonInclude(JsonInclude.Include.NON_NULL)
public record PaymentResponse(
        String id,
        long amount,
        String currency,
        String status,
        String chargeId,
        String declineReason,
        Instant createdAt) {

    static PaymentResponse from(Payment payment) {
        return new PaymentResponse(
                payment.id(),
                payment.amountMinor(),
                payment.currency(),
                payment.status().name().toLowerCase(Locale.ROOT),
                payment.gatewayChargeId(),
                payment.declineReason(),
                payment.createdAt());
    }
}
