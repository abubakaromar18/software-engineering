package dev.omar.isolation.db;

import java.sql.Connection;

/** The four SQL-standard isolation levels, mapped to their JDBC constants. */
public enum IsolationLevel {
    READ_UNCOMMITTED(Connection.TRANSACTION_READ_UNCOMMITTED),
    READ_COMMITTED(Connection.TRANSACTION_READ_COMMITTED),
    REPEATABLE_READ(Connection.TRANSACTION_REPEATABLE_READ),
    SERIALIZABLE(Connection.TRANSACTION_SERIALIZABLE);

    private final int jdbcConstant;

    IsolationLevel(int jdbcConstant) {
        this.jdbcConstant = jdbcConstant;
    }

    public int jdbcConstant() {
        return jdbcConstant;
    }

    /** The level as written in SQL, for example {@code REPEATABLE READ}. */
    public String sql() {
        return name().replace('_', ' ');
    }
}
