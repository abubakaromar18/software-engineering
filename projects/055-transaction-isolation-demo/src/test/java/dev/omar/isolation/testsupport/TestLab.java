package dev.omar.isolation.testsupport;

import dev.omar.isolation.db.DatabaseConfig;
import dev.omar.isolation.db.LabDatabase;
import java.sql.SQLException;

/**
 * Connects tests to the PostgreSQL server described by LAB_DB_*. There is no in-memory substitute:
 * the behaviour under test is PostgreSQL's own concurrency control. If no server is reachable the
 * tests fail rather than skip, so a green run always means the experiments really ran.
 */
public final class TestLab {
    private TestLab() {
    }

    public static DatabaseConfig config() {
        return DatabaseConfig.fromEnvironment(System.getenv());
    }

    public static LabDatabase open() throws SQLException {
        LabDatabase database = LabDatabase.open(config());
        database.reset();
        return database;
    }
}
