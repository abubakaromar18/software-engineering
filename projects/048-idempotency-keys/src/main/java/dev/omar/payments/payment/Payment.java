package dev.omar.payments.payment;

import java.time.Instant;
import java.util.Objects;

/** A payment attempt and its result, as recorded by this service. */
public record Payment(
        String id,
        long amountMinor,
        String currency,
        PaymentStatus status,
        String gatewayChargeId,
        String declineReason,
        Instant createdAt) {

    public enum PaymentStatus { SUCCEEDED, DECLINED }

    public Payment {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(currency, "currency");
        Objects.requireNonNull(status, "status");
        Objects.requireNonNull(createdAt, "createdAt");
        if (status == PaymentStatus.SUCCEEDED && gatewayChargeId == null) {
            throw new IllegalArgumentException("A succeeded payment needs a gateway charge id");
        }
        if (status == PaymentStatus.DECLINED && declineReason == null) {
            throw new IllegalArgumentException("A declined payment needs a reason");
        }
    }

    public boolean succeeded() {
        return status == PaymentStatus.SUCCEEDED;
    }
}
