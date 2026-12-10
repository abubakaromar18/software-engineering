package dev.omar.payments.payment;

/**
 * Port to the external payment processor (Stripe, Adyen, a bank...).
 *
 * <p>The {@code idempotencyKey} is forwarded so that the processor de-duplicates too. That is what
 * makes the whole chain safe: if this service crashes after the processor charged the card but
 * before it stored the response, the client's retry re-runs the operation, and the processor
 * recognises the key and returns the original charge instead of charging twice.
 */
public interface PaymentGateway {

    /** Result of asking the processor to charge a source. */
    sealed interface ChargeResult {
        record Approved(String chargeId) implements ChargeResult {}

        record Declined(String reason) implements ChargeResult {}
    }

    /**
     * @throws GatewayUnavailableException if the processor could not be reached or timed out;
     *     the outcome is unknown and the call is safe to retry with the same key
     */
    ChargeResult charge(ChargeCommand command, String idempotencyKey);
}
