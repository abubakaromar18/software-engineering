package dev.omar.isolation.interleave;

import java.sql.SQLException;
import java.time.Duration;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/** A step that has been sent to the server and may still be waiting there. */
public final class Pending<T> {
    private static final Duration TIMEOUT = Duration.ofSeconds(20);
    private static final Duration POLL_INTERVAL = Duration.ofMillis(5);

    private final Session session;
    private final String label;
    private final Future<T> future;
    private final LockMonitor monitor;
    private boolean waited;

    Pending(Session session, String label, Future<T> future, LockMonitor monitor) {
        this.session = session;
        this.label = label;
        this.future = future;
        this.monitor = monitor;
    }

    /**
     * Returns once the server reports that this step is waiting for a lock. This is what makes the
     * interleaving exact: a sleep would only make it likely.
     */
    public Pending<T> awaitBlocked() throws SQLException {
        long deadline = System.nanoTime() + TIMEOUT.toNanos();
        while (!monitor.isBlocked(session.backendPid())) {
            if (future.isDone()) {
                throw new ScriptException(session.name() + " should have waited for a lock at: " + label);
            }
            if (System.nanoTime() > deadline) {
                throw new ScriptException(session.name() + " neither finished nor waited for a lock at: " + label);
            }
            pause();
        }
        waited = true;
        session.note(label + " ... waits for a lock");
        return this;
    }

    /** Waits for the step to finish and records how it ended. */
    public StepResult<T> result() {
        StepResult<T> result = await();
        String step = waited ? "... continues: " + label : label;
        session.note(switch (result) {
            case StepResult.Completed<T>(T value) -> value == null ? step : step + " -> " + value;
            case StepResult.Failed<T>(SQLException error) -> step + " -> ERROR " + describe(error);
        });
        return result;
    }

    private StepResult<T> await() {
        try {
            return new StepResult.Completed<>(future.get(TIMEOUT.toMillis(), TimeUnit.MILLISECONDS));
        } catch (ExecutionException e) {
            if (e.getCause() instanceof SQLException error) {
                return new StepResult.Failed<>(error);
            }
            throw new ScriptException("step failed: " + label, e.getCause());
        } catch (TimeoutException e) {
            throw new ScriptException(session.name() + " did not finish: " + label, e);
        } catch (InterruptedException e) {
            throw interrupted(e);
        }
    }

    private static void pause() {
        try {
            Thread.sleep(POLL_INTERVAL);
        } catch (InterruptedException e) {
            throw interrupted(e);
        }
    }

    private static ScriptException interrupted(InterruptedException e) {
        Thread.currentThread().interrupt();
        return new ScriptException("interrupted", e);
    }

    /** SQLSTATE plus the first line of the message; the rest is server detail. */
    private static String describe(SQLException error) {
        String message = error.getMessage().lines().findFirst().orElse("").replaceFirst("^ERROR: ", "");
        return error.getSQLState() == null ? message : error.getSQLState() + " " + message;
    }
}
