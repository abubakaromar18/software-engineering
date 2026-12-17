package dev.omar.isolation.interleave;

import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.Sql;
import dev.omar.isolation.db.SqlWork;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * One database connection with its own thread, driven step by step from a script.
 *
 * <p>The thread is what lets a script continue in T1 while T2 is stuck waiting for T1's lock.
 */
public final class Session implements AutoCloseable {
    private final String name;
    private final Connection connection;
    private final int backendPid;
    private final Timeline timeline;
    private final LockMonitor monitor;
    private final ExecutorService worker;
    private final List<Runnable> afterCommit = new ArrayList<>();

    Session(String name, Connection connection, Timeline timeline, LockMonitor monitor) throws SQLException {
        this.name = name;
        this.connection = connection;
        this.timeline = timeline;
        this.monitor = monitor;
        this.backendPid = Sql.one(connection, row -> row.getInt(1), "SELECT pg_backend_pid()");
        this.worker = Executors.newSingleThreadExecutor(
                task -> Thread.ofPlatform().daemon().name("session-" + name).unstarted(task));
    }

    public void begin(IsolationLevel level) throws SQLException {
        run("BEGIN " + level.sql(), c -> {
            c.setAutoCommit(true); // the level can only be changed between transactions
            c.setTransactionIsolation(level.jdbcConstant());
            c.setAutoCommit(false);
            return null;
        });
    }

    /** Sends a step and returns at once. Use it when the step is expected to wait for a lock. */
    public <T> Pending<T> start(String label, SqlWork<T> work) {
        return new Pending<>(this, label, worker.submit(() -> work.execute(connection)), monitor);
    }

    /** Runs a step that may fail with a database error the script wants to look at. */
    public <T> StepResult<T> attempt(String label, SqlWork<T> work) {
        return start(label, work).result();
    }

    /** Runs a step that must succeed. */
    public <T> T run(String label, SqlWork<T> work) throws SQLException {
        return attempt(label, work).orThrow();
    }

    /** Registers an action that runs only if the current transaction commits. */
    public void afterCommit(Runnable action) {
        afterCommit.add(action);
    }

    public StepResult<Void> attemptCommit() {
        StepResult<Void> result = attempt("COMMIT", c -> {
            c.commit();
            return null;
        });
        List<Runnable> actions = List.copyOf(afterCommit);
        afterCommit.clear();
        if (result instanceof StepResult.Completed<Void>) {
            actions.forEach(Runnable::run);
        }
        return result;
    }

    public void commit() throws SQLException {
        attemptCommit().orThrow();
    }

    public void rollback() throws SQLException {
        afterCommit.clear();
        run("ROLLBACK", c -> {
            c.rollback();
            return null;
        });
    }

    /** Adds a line to this session's column of the timeline. */
    public void note(String text) {
        timeline.record(name, text);
    }

    String name() {
        return name;
    }

    int backendPid() {
        return backendPid;
    }

    /** Aborts rather than closes, because a failed script can leave a statement waiting on the server. */
    @Override
    public void close() throws SQLException {
        worker.shutdownNow();
        connection.abort(Runnable::run);
    }
}
