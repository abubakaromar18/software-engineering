package dev.omar.isolation.interleave;

import dev.omar.isolation.db.SqlStates;
import java.sql.SQLException;
import java.util.function.Predicate;

/** How a step ended. A database error is an expected outcome here, so it is a value, not an exception. */
public sealed interface StepResult<T> {

    record Completed<T>(T value) implements StepResult<T> {
    }

    record Failed<T>(SQLException error) implements StepResult<T> {
    }

    default T orThrow() throws SQLException {
        return switch (this) {
            case Completed<T>(T value) -> value;
            case Failed<T>(SQLException error) -> throw error;
        };
    }

    /** True if the server chose this transaction as the loser of a conflict. Rethrows any other error. */
    default boolean lostConflict() throws SQLException {
        return failedWith(SqlStates::isRetryable);
    }

    /** True if the step failed with the given SQLSTATE. Rethrows any other error. */
    default boolean failedWith(String sqlState) throws SQLException {
        return failedWith(e -> sqlState.equals(e.getSQLState()));
    }

    private boolean failedWith(Predicate<SQLException> expected) throws SQLException {
        if (this instanceof Failed<T>(SQLException error)) {
            if (expected.test(error)) {
                return true;
            }
            throw error;
        }
        return false;
    }
}
