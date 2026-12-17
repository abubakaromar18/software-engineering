package dev.omar.isolation.db;

import java.io.IOException;
import java.io.InputStream;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.SQLException;
import java.sql.Statement;

/**
 * Owns the lab's schema and the autocommit connection used to set up and inspect it.
 *
 * <p>Two labs sharing one schema would truncate each other's tables in the middle of an experiment,
 * so an instance holds a session-level advisory lock for as long as it is open.
 */
public final class LabDatabase implements AutoCloseable {
    static final String SCHEMA = "isolation_lab";

    private final DatabaseConfig config;
    private final Connection admin;

    private LabDatabase(DatabaseConfig config, Connection admin) {
        this.config = config;
        this.admin = admin;
    }

    public static LabDatabase open(DatabaseConfig config) throws SQLException {
        Connection admin = config.connect("lab-admin");
        try {
            boolean claimed = Sql.one(admin, row -> row.getBoolean(1),
                    "SELECT pg_try_advisory_lock(hashtext(?))", SCHEMA);
            if (!claimed) {
                throw new SQLException("another isolation lab is already running against " + config);
            }
            runScript(admin, "/schema.sql");
            return new LabDatabase(config, admin);
        } catch (SQLException | RuntimeException e) {
            admin.close();
            throw e;
        }
    }

    /** Puts every table back to its starting contents. */
    public void reset() throws SQLException {
        runScript(admin, "/fixtures.sql");
    }

    /** Opens a new connection, separate from the admin one. The caller closes it. */
    public Connection connect(String applicationName) throws SQLException {
        return config.connect(applicationName);
    }

    /** Runs work in autocommit mode, outside any experiment transaction, so it sees committed data only. */
    public <T> T inspect(SqlWork<T> work) throws SQLException {
        return work.execute(admin);
    }

    @Override
    public void close() throws SQLException {
        admin.close(); // also releases the advisory lock
    }

    private static void runScript(Connection connection, String resource) throws SQLException {
        try (Statement statement = connection.createStatement()) {
            statement.execute(read(resource));
        }
    }

    private static String read(String resource) {
        try (InputStream in = LabDatabase.class.getResourceAsStream(resource)) {
            if (in == null) {
                throw new IllegalStateException("missing classpath resource " + resource);
            }
            return new String(in.readAllBytes(), StandardCharsets.UTF_8);
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }
}
