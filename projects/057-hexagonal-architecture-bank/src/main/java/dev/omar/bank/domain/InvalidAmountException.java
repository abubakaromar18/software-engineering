package dev.omar.bank.domain;

/** An amount was malformed, negative where it must be positive, or had fractional cents. */
public final class InvalidAmountException extends DomainException {

    private static final long serialVersionUID = 1L;

    public InvalidAmountException(String message) {
        super(message);
    }
}
