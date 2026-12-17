package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.LOST_UPDATE;
import static dev.omar.isolation.experiment.Verdict.ANOMALY;
import static dev.omar.isolation.experiment.Verdict.PREVENTED;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.SqlWork;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.interleave.Pending;
import dev.omar.isolation.interleave.Session;
import dev.omar.isolation.interleave.Stage;
import java.sql.SQLException;
import java.util.List;

/** Alice has 100. T1 withdraws 30 and T2 withdraws 50 at the same time, so 20 must remain. */
public final class LostUpdates {
    private static final int ALICE = 1;
    private static final long T1_AMOUNT = 30;
    private static final long T2_AMOUNT = 50;
    private static final String RETRY = "(conflict: run the transaction again)";

    private LostUpdates() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(LOST_UPDATE, "read-committed",
                        "READ COMMITTED, balance computed in the application", ANOMALY,
                        stage -> readThenWrite(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(LOST_UPDATE, "repeatable-read",
                        "REPEATABLE READ with retry: first updater wins", PREVENTED,
                        stage -> readThenWrite(stage, IsolationLevel.REPEATABLE_READ)),
                new Experiment(LOST_UPDATE, "select-for-update",
                        "READ COMMITTED with an exclusive row lock", PREVENTED,
                        LostUpdates::lockThenWrite),
                new Experiment(LOST_UPDATE, "atomic-update",
                        "READ COMMITTED, balance computed inside the UPDATE", PREVENTED,
                        LostUpdates::updateInPlace),
                new Experiment(LOST_UPDATE, "version-check",
                        "READ COMMITTED with an optimistic version column", PREVENTED,
                        LostUpdates::writeIfUnchanged));
    }

    /** The same application code at two levels. Only REPEATABLE READ tells T2 that its read is stale. */
    private static Observation readThenWrite(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        long seenByT1 = read(t1);
        t2.begin(level);
        long seenByT2 = read(t2);
        t1.run(setLabel(seenByT1 - T1_AMOUNT), set(seenByT1 - T1_AMOUNT));
        t1.commit();

        boolean conflict = t2.attempt(setLabel(seenByT2 - T2_AMOUNT), set(seenByT2 - T2_AMOUNT)).lostConflict();
        if (conflict) {
            t2.rollback();
            t2.note(RETRY);
            t2.begin(level);
            long fresh = read(t2);
            t2.run(setLabel(fresh - T2_AMOUNT), set(fresh - T2_AMOUNT));
        }
        t2.commit();

        return judge(stage);
    }

    private static Observation lockThenWrite(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();
        String lockAndRead = "SELECT balance FOR UPDATE";

        t1.begin(IsolationLevel.READ_COMMITTED);
        long seenByT1 = t1.run(lockAndRead, c -> Accounts.balanceForUpdate(c, ALICE));
        t2.begin(IsolationLevel.READ_COMMITTED);
        Pending<Long> blockedRead = t2.start(lockAndRead, c -> Accounts.balanceForUpdate(c, ALICE)).awaitBlocked();
        t1.run(setLabel(seenByT1 - T1_AMOUNT), set(seenByT1 - T1_AMOUNT));
        t1.commit();

        long seenByT2 = blockedRead.result().orThrow();
        t2.run(setLabel(seenByT2 - T2_AMOUNT), set(seenByT2 - T2_AMOUNT));
        t2.commit();

        return judge(stage);
    }

    private static Observation updateInPlace(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(IsolationLevel.READ_COMMITTED);
        t1.run("UPDATE balance = balance - 30", withdraw(T1_AMOUNT));
        t2.begin(IsolationLevel.READ_COMMITTED);
        Pending<Void> blockedWrite = t2.start("UPDATE balance = balance - 50", withdraw(T2_AMOUNT)).awaitBlocked();
        t1.commit();
        blockedWrite.result().orThrow();
        t2.commit();

        return judge(stage);
    }

    private static Observation writeIfUnchanged(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(IsolationLevel.READ_COMMITTED);
        Accounts.Versioned seenByT1 = readVersioned(t1);
        t2.begin(IsolationLevel.READ_COMMITTED);
        Accounts.Versioned seenByT2 = readVersioned(t2);
        t1.run(versionedLabel(seenByT1, T1_AMOUNT), setIfUnchanged(seenByT1, T1_AMOUNT));
        t1.commit();

        if (t2.attempt(versionedLabel(seenByT2, T2_AMOUNT), setIfUnchanged(seenByT2, T2_AMOUNT)).lostConflict()) {
            t2.rollback();
            t2.note(RETRY);
            t2.begin(IsolationLevel.READ_COMMITTED);
            Accounts.Versioned fresh = readVersioned(t2);
            t2.run(versionedLabel(fresh, T2_AMOUNT), setIfUnchanged(fresh, T2_AMOUNT));
        }
        t2.commit();

        return judge(stage);
    }

    private static Observation judge(Stage stage) throws SQLException {
        long expected = 100 - T1_AMOUNT - T2_AMOUNT;
        long actual = stage.inspect(c -> Accounts.balance(c, ALICE));
        return Observation.of(actual != expected,
                "100 - 30 - 50 should leave " + expected + "; the account holds " + actual);
    }

    private static long read(Session session) throws SQLException {
        return session.run("SELECT balance", c -> Accounts.balance(c, ALICE));
    }

    private static String setLabel(long balance) {
        return "UPDATE balance = " + balance;
    }

    private static SqlWork<Void> set(long balance) {
        return c -> {
            Accounts.setBalance(c, ALICE, balance);
            return null;
        };
    }

    private static SqlWork<Void> withdraw(long amount) {
        return c -> {
            Accounts.withdrawAtomically(c, ALICE, amount);
            return null;
        };
    }

    private static Accounts.Versioned readVersioned(Session session) throws SQLException {
        return session.run("SELECT balance, version", c -> Accounts.versioned(c, ALICE));
    }

    private static String versionedLabel(Accounts.Versioned seen, long amount) {
        return setLabel(seen.balance() - amount) + " IF version = " + seen.version();
    }

    private static SqlWork<Void> setIfUnchanged(Accounts.Versioned seen, long amount) {
        return c -> {
            Accounts.setBalanceIfUnchanged(c, ALICE, seen.balance() - amount, seen.version());
            return null;
        };
    }
}
