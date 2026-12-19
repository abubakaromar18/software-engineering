package dev.omar.bank.adapter.out.jdbc;

import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.SQLException;

/** Where connections come from. A pool (HikariCP, ...) would implement this in production. */
@FunctionalInterface
public interface ConnectionFactory {

    Connection open() throws SQLException;

    static ConnectionFactory driverManager(String url, String user, String password) {
        return () -> DriverManager.getConnection(url, user, password);
    }
}
