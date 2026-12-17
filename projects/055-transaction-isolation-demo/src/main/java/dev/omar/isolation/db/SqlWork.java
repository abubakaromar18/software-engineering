package dev.omar.isolation.db;

import java.sql.Connection;
import java.sql.SQLException;

/** A unit of work against a connection. It never begins, commits or rolls back; its caller does. */
@FunctionalInterface
public interface SqlWork<T> {
    T execute(Connection connection) throws SQLException;
}
