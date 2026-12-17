package dev.omar.isolation.db;

import java.sql.SQLException;

/** The PostgreSQL error codes this project reacts to. */
public final class SqlStates {
    public static final String SERIALIZATION_FAILURE = "40001";
    public static final String DEADLOCK_DETECTED = "40P01";
    public static final String EXCLUSION_VIOLATION = "23P01";

    private SqlStates() {
    }

    /**
     * Whether running the whole transaction again is safe and may succeed. For both codes the server
     * guarantees the transaction was rolled back. A lost connection is deliberately not included:
     * if it drops during COMMIT, the client cannot know whether the work was applied.
     */
    public static boolean isRetryable(SQLException e) {
        return e instanceof StaleVersionException
                || SERIALIZATION_FAILURE.equals(e.getSQLState())
                || DEADLOCK_DETECTED.equals(e.getSQLState());
    }
}
