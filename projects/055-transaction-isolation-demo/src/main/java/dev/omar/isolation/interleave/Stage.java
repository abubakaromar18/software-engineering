package dev.omar.isolation.interleave;

import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.db.SqlWork;
import java.sql.Connection;
import java.sql.SQLException;

/** Two sessions, T1 and T2, and the timeline they share. */
public final class Stage implements AutoCloseable {
    private final LabDatabase database;
    private final Timeline timeline = new Timeline();
    private final Session t1;
    private final Session t2;

    public Stage(LabDatabase database) throws SQLException {
        this.database = database;
        this.t1 = openSession("T1");
        try {
            this.t2 = openSession("T2");
        } catch (SQLException | RuntimeException e) {
            t1.close();
            throw e;
        }
    }

    public Session t1() {
        return t1;
    }

    public Session t2() {
        return t2;
    }

    public Timeline timeline() {
        return timeline;
    }

    /** Looks at committed data from outside both transactions. */
    public <T> T inspect(SqlWork<T> work) throws SQLException {
        return database.inspect(work);
    }

    @Override
    public void close() throws SQLException {
        try (t1; t2) {
            // both are closed even if closing one fails
        }
    }

    private Session openSession(String name) throws SQLException {
        Connection connection = database.connect("lab-" + name);
        try {
            return new Session(name, connection, timeline, new LockMonitor(database));
        } catch (SQLException | RuntimeException e) {
            connection.close();
            throw e;
        }
    }
}
