package dev.omar.bank.application.port.in;

/**
 * The operation kept colliding with concurrent writers and gave up. Safe for the caller to retry.
 * Lives on the driving side so adapters never need to know about persistence exceptions.
 */
public final class ConflictException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public ConflictException(String message, Throwable cause) {
        super(message, cause);
    }
}
