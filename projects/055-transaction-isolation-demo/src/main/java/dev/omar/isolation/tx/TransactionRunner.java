package dev.omar.isolation.tx;

import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.SqlStates;
import dev.omar.isolation.db.SqlWork;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.random.RandomGenerator;

/**
 * Runs work in a transaction and repeats the <em>whole</em> transaction when the server aborts it
 * because of a conflict.
 *
 * <p>Repeating only the failed statement would be wrong: the values it was computed from came from a
 * snapshot that is now known to be stale. For the same reason the work must have no side effects
 * outside the database, since it may run several times.
 */
public final class TransactionRunner {

    /** The value the work returned, and how many attempts it took. */
    public record Result<T>(T value, int attempts) {
    }

    private final RetryPolicy policy;
    private final Sleeper sleeper;
    private final RandomGenerator random;

    public TransactionRunner(RetryPolicy policy, Sleeper sleeper, RandomGenerator random) {
        this.policy = policy;
        this.sleeper = sleeper;
        this.random = random;
    }

    public <T> Result<T> run(Connection connection, IsolationLevel level, SqlWork<T> work)
            throws SQLException, InterruptedException {
        for (int attempt = 1; ; attempt++) {
            try {
                return new Result<>(runOnce(connection, level, work), attempt);
            } catch (SQLException e) {
                if (!SqlStates.isRetryable(e) || attempt == policy.maxAttempts()) {
                    throw e;
                }
            }
            sleeper.sleep(policy.delay(attempt, random));
        }
    }

    private static <T> T runOnce(Connection connection, IsolationLevel level, SqlWork<T> work)
            throws SQLException {
        connection.setTransactionIsolation(level.jdbcConstant());
        connection.setAutoCommit(false);
        try {
            T value = work.execute(connection);
            connection.commit(); // under SERIALIZABLE this can fail too, so it belongs inside the try
            return value;
        } catch (SQLException | RuntimeException e) {
            rollbackKeeping(e, connection);
            throw e;
        }
    }

    private static void rollbackKeeping(Exception original, Connection connection) {
        try {
            connection.rollback();
        } catch (SQLException rollbackFailure) {
            original.addSuppressed(rollbackFailure);
        }
    }
}
