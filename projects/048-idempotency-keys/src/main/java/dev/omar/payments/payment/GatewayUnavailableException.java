package dev.omar.payments.payment;

/** The payment processor could not give a definite answer. Retrying with the same key is safe. */
public class GatewayUnavailableException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public GatewayUnavailableException(String message) {
        super(message);
    }
}
