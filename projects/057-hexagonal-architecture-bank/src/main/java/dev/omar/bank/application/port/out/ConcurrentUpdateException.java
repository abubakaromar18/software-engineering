package dev.omar.bank.application.port.out;

/** Optimistic-lock failure: the row changed between read and write. */
public final class ConcurrentUpdateException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public ConcurrentUpdateException(String message) {
        super(message);
    }
}
