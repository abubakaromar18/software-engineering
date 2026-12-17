package dev.omar.isolation.db;

import java.sql.SQLException;

/** An optimistic version check matched no row: somebody else changed it after we read it. */
public final class StaleVersionException extends SQLException {
    private static final long serialVersionUID = 1L;

    public StaleVersionException(int accountId, int expectedVersion) {
        super("account " + accountId + " is no longer at version " + expectedVersion);
    }
}
