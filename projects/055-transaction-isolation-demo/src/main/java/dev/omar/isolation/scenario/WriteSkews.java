package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.WRITE_SKEW;
import static dev.omar.isolation.experiment.Verdict.ANOMALY;
import static dev.omar.isolation.experiment.Verdict.PREVENTED;

import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.Sql;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.interleave.Pending;
import dev.omar.isolation.interleave.Session;
import dev.omar.isolation.interleave.Stage;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.List;

/**
 * Ada and Ben are both on call, and at least one doctor must stay on call. Both ask to leave at the
 * same time. Each transaction checks the rule, finds two doctors, and changes only its own row.
 */
public final class WriteSkews {
    private static final int MINIMUM_ON_CALL = 1;

    private WriteSkews() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(WRITE_SKEW, "read-committed", "READ COMMITTED", ANOMALY,
                        stage -> checkThenLeave(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(WRITE_SKEW, "repeatable-read",
                        "REPEATABLE READ: no row is written twice, so no conflict is seen", ANOMALY,
                        stage -> checkThenLeave(stage, IsolationLevel.REPEATABLE_READ)),
                new Experiment(WRITE_SKEW, "serializable",
                        "SERIALIZABLE with retry: the dependency cycle is detected", PREVENTED,
                        stage -> checkThenLeave(stage, IsolationLevel.SERIALIZABLE)),
                new Experiment(WRITE_SKEW, "select-for-update",
                        "READ COMMITTED, locking every row the rule depends on", PREVENTED,
                        WriteSkews::lockThenLeave));
    }

    private static Observation checkThenLeave(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        List<String> seenByT1 = onCall(t1);
        t2.begin(level);
        List<String> seenByT2 = onCall(t2);
        leaveIfAllowed(t1, "Ada", seenByT1);
        leaveIfAllowed(t2, "Ben", seenByT2);
        t1.commit();

        if (t2.attemptCommit().lostConflict()) {
            t2.note("(conflict: run the transaction again)");
            t2.begin(level);
            leaveIfAllowed(t2, "Ben", onCall(t2));
            t2.commit();
        }

        return judge(stage);
    }

    private static Observation lockThenLeave(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();
        String lockAndRead = "SELECT on_call doctors FOR UPDATE";

        t1.begin(IsolationLevel.READ_COMMITTED);
        List<String> seenByT1 = t1.run(lockAndRead, WriteSkews::lockOnCall);
        t2.begin(IsolationLevel.READ_COMMITTED);
        Pending<List<String>> blockedRead = t2.start(lockAndRead, WriteSkews::lockOnCall).awaitBlocked();
        leaveIfAllowed(t1, "Ada", seenByT1);
        t1.commit();

        // After the wait PostgreSQL checks the WHERE clause again, so Ada is no longer in the result.
        leaveIfAllowed(t2, "Ben", blockedRead.result().orThrow());
        t2.commit();

        return judge(stage);
    }

    /** The application's rule. It is correct for what the transaction saw, which is the whole problem. */
    private static void leaveIfAllowed(Session session, String doctor, List<String> onCall) throws SQLException {
        if (onCall.size() > MINIMUM_ON_CALL) {
            session.run("UPDATE " + doctor + " off call", c -> {
                Sql.update(c, "UPDATE doctors SET on_call = false WHERE name = ?", doctor);
                return null;
            });
        } else {
            session.note("(" + doctor + " must stay: last one on call)");
        }
    }

    private static List<String> onCall(Session session) throws SQLException {
        return session.run("SELECT on_call doctors", WriteSkews::readOnCall);
    }

    private static List<String> readOnCall(Connection c) throws SQLException {
        return Sql.list(c, row -> row.getString(1), "SELECT name FROM doctors WHERE on_call ORDER BY name");
    }

    /** The fixed order means two of these queue up behind each other instead of deadlocking. */
    private static List<String> lockOnCall(Connection c) throws SQLException {
        return Sql.list(c, row -> row.getString(1),
                "SELECT name FROM doctors WHERE on_call ORDER BY name FOR UPDATE");
    }

    private static Observation judge(Stage stage) throws SQLException {
        List<String> remaining = stage.inspect(WriteSkews::readOnCall);
        return Observation.of(remaining.size() < MINIMUM_ON_CALL, "doctors still on call: " + remaining);
    }
}
