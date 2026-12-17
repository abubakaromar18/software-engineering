package dev.omar.isolation.interleave;

import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.db.Sql;
import java.sql.SQLException;

/** Asks the server whether a session is waiting for a lock that another session holds. */
final class LockMonitor {
    private final LabDatabase database;

    LockMonitor(LabDatabase database) {
        this.database = database;
    }

    boolean isBlocked(int backendPid) throws SQLException {
        return database.inspect(connection -> Sql.one(connection, row -> row.getBoolean(1),
                "SELECT cardinality(pg_blocking_pids(?)) > 0", backendPid));
    }
}
