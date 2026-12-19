package dev.omar.bank.adapter.out.jdbc;

import dev.omar.bank.application.port.out.TransactionManager;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.Objects;
import java.util.function.Supplier;

/**
 * One JDBC transaction per unit of work. The open connection is bound to the calling thread so the
 * repositories can join it without it appearing in any port signature.
 */
public final class JdbcTransactionManager implements TransactionManager {

    private final ConnectionFactory connections;
    private final ThreadLocal<Connection> current = new ThreadLocal<>();

    public JdbcTransactionManager(ConnectionFactory connections) {
        this.connections = Objects.requireNonNull(connections, "connections");
    }

    @Override
    public <T> T inTransaction(Supplier<T> work) {
        if (current.get() != null) {
            return work.get(); // nested call joins the outer transaction
        }
        try (Connection connection = connections.open()) {
            connection.setAutoCommit(false);
            current.set(connection);
            try {
                T result = work.get();
                connection.commit();
                return result;
            } catch (RuntimeException | Error e) {
                rollbackQuietly(connection, e);
                throw e;
            } finally {
                current.remove();
            }
        } catch (SQLException e) {
            throw new PersistenceException("transaction failed", e);
        }
    }

    /** The connection of the transaction running on this thread. */
    Connection connection() {
        Connection connection = current.get();
        if (connection == null) {
            throw new IllegalStateException("JDBC repositories must be used inside a transaction");
        }
        return connection;
    }

    private static void rollbackQuietly(Connection connection, Throwable cause) {
        try {
            connection.rollback();
        } catch (SQLException rollbackFailure) {
            cause.addSuppressed(rollbackFailure);
        }
    }
}
