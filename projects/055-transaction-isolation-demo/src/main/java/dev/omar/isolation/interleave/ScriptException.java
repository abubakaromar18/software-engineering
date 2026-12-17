package dev.omar.isolation.interleave;

/** The database did not follow the script, for example a step that should wait for a lock did not. */
public final class ScriptException extends RuntimeException {
    private static final long serialVersionUID = 1L;

    ScriptException(String message) {
        super(message);
    }

    ScriptException(String message, Throwable cause) {
        super(message, cause);
    }
}
