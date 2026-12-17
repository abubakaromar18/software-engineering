package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.NON_REPEATABLE_READ;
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

/** T1 reads a balance twice. T2 withdraws in between. */
public final class NonRepeatableReads {
    private static final int ALICE = 1;
    private static final SqlWork<Void> WITHDRAW_40 = c -> {
        Accounts.withdrawAtomically(c, ALICE, 40);
        return null;
    };

    private NonRepeatableReads() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(NON_REPEATABLE_READ, "read-committed",
                        "READ COMMITTED: each statement gets a new snapshot", ANOMALY,
                        stage -> readTwice(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(NON_REPEATABLE_READ, "repeatable-read",
                        "REPEATABLE READ: one snapshot for the whole transaction", PREVENTED,
                        stage -> readTwice(stage, IsolationLevel.REPEATABLE_READ)),
                new Experiment(NON_REPEATABLE_READ, "select-for-share",
                        "READ COMMITTED with a shared row lock", PREVENTED,
                        NonRepeatableReads::readTwiceHoldingLock));
    }

    private static Observation readTwice(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        long first = t1.run("SELECT balance", c -> Accounts.balance(c, ALICE));
        t2.begin(IsolationLevel.READ_COMMITTED);
        t2.run("UPDATE balance = balance - 40", WITHDRAW_40);
        t2.commit();
        long second = t1.run("SELECT balance", c -> Accounts.balance(c, ALICE));
        t1.commit();

        return judge(first, second);
    }

    private static Observation readTwiceHoldingLock(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(IsolationLevel.READ_COMMITTED);
        long first = t1.run("SELECT balance FOR SHARE", c -> Accounts.balanceForShare(c, ALICE));
        t2.begin(IsolationLevel.READ_COMMITTED);
        Pending<Void> withdrawal = t2.start("UPDATE balance = balance - 40", WITHDRAW_40).awaitBlocked();
        long second = t1.run("SELECT balance", c -> Accounts.balance(c, ALICE));
        t1.commit();
        withdrawal.result().orThrow();
        t2.commit();

        return judge(first, second);
    }

    private static Observation judge(long first, long second) {
        return Observation.of(first != second, "T1 read " + first + ", then " + second);
    }
}
