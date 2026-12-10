package dev.omar.payments.payment;

import java.time.Clock;
import java.util.Objects;
import java.util.Optional;
import java.util.UUID;
import java.util.function.Supplier;

/**
 * Business logic for taking a payment. Deliberately unaware of idempotency keys at the HTTP level:
 * it only forwards a key to the processor. Retry safety is layered on by the caller, which keeps
 * this class focused on what a payment <em>is</em>.
 */
public final class PaymentService {

    private final PaymentGateway gateway;
    private final PaymentRepository repository;
    private final Clock clock;
    private final Supplier<String> paymentIds;

    public PaymentService(PaymentGateway gateway, PaymentRepository repository, Clock clock) {
        this(gateway, repository, clock, () -> "pay_" + UUID.randomUUID().toString().replace("-", ""));
    }

    public PaymentService(
            PaymentGateway gateway, PaymentRepository repository, Clock clock, Supplier<String> paymentIds) {
        this.gateway = Objects.requireNonNull(gateway, "gateway");
        this.repository = Objects.requireNonNull(repository, "repository");
        this.clock = Objects.requireNonNull(clock, "clock");
        this.paymentIds = Objects.requireNonNull(paymentIds, "paymentIds");
    }

    /**
     * Charges the source and records the outcome. A decline is a normal, recorded result; only an
     * unreachable processor is an exception.
     *
     * @throws GatewayUnavailableException if the processor gave no definite answer
     */
    public Payment pay(ChargeCommand command, String idempotencyKey) {
        var result = gateway.charge(command, idempotencyKey);
        var payment = switch (result) {
            case PaymentGateway.ChargeResult.Approved(var chargeId) -> new Payment(
                    paymentIds.get(), command.amountMinor(), command.currency(),
                    Payment.PaymentStatus.SUCCEEDED, chargeId, null, clock.instant());
            case PaymentGateway.ChargeResult.Declined(var reason) -> new Payment(
                    paymentIds.get(), command.amountMinor(), command.currency(),
                    Payment.PaymentStatus.DECLINED, null, reason, clock.instant());
        };
        repository.save(payment);
        return payment;
    }

    public Optional<Payment> find(String paymentId) {
        return repository.findById(paymentId);
    }
}
