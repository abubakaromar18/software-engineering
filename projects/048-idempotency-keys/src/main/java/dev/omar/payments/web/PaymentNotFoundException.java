package dev.omar.payments.web;

/** No payment exists with the requested id. Mapped to 404. */
class PaymentNotFoundException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    PaymentNotFoundException(String paymentId) {
        super("No payment with id " + paymentId);
    }
}
