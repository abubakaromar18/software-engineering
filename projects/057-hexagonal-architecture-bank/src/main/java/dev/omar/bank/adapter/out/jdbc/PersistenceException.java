package dev.omar.bank.adapter.out.jdbc;

/** Unchecked wrapper so {@link java.sql.SQLException} never leaks past the adapter. */
public final class PersistenceException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public PersistenceException(String message, Throwable cause) {
        super(message, cause);
    }
}
