package dev.omar.bank.domain;

/** A business rule was violated. Adapters translate this into their own error format. */
public class DomainException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public DomainException(String message) {
        super(message);
    }
}
