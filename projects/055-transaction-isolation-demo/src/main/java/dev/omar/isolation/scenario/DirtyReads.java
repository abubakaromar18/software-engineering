package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.DIRTY_READ;
import static dev.omar.isolation.experiment.Verdict.ANOMALY;
import static dev.omar.isolation.experiment.Verdict.PREVENTED;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.Sql;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.interleave.Session;
import dev.omar.isolation.interleave.Stage;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * T1 changes a balance and then rolls back. Does T2 see the value that never existed?
 *
 * <p>PostgreSQL has no dirty reads at any level: READ UNCOMMITTED is accepted but behaves like
 * READ COMMITTED. Applications bring them back by copying uncommitted data somewhere the database
 * does not control, so the lab reproduces the anomaly with a cache.
 */
public final class DirtyReads {
    private static final int ALICE = 1;
    private static final long UNCOMMITTED_BALANCE = 999;

    private DirtyReads() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(DIRTY_READ, "read-uncommitted",
                        "READ UNCOMMITTED, which PostgreSQL treats as READ COMMITTED", PREVENTED,
                        stage -> readFromDatabase(stage, IsolationLevel.READ_UNCOMMITTED)),
                new Experiment(DIRTY_READ, "read-committed", "READ COMMITTED", PREVENTED,
                        stage -> readFromDatabase(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(DIRTY_READ, "cache-before-commit",
                        "cache filled inside the transaction", ANOMALY,
                        stage -> readThroughCache(stage, CacheWrite.BEFORE_COMMIT)),
                new Experiment(DIRTY_READ, "cache-after-commit",
                        "cache filled by an after-commit hook", PREVENTED,
                        stage -> readThroughCache(stage, CacheWrite.AFTER_COMMIT)));
    }

    private static Observation readFromDatabase(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        t1.run("UPDATE balance = 999", DirtyReads::setUncommittedBalance);
        t2.begin(level);
        String actualLevel = t2.run("SHOW transaction_isolation", c ->
                Sql.one(c, row -> row.getString(1), "SHOW transaction_isolation"));
        long seen = t2.run("SELECT balance", c -> Accounts.balance(c, ALICE));
        t2.commit();
        t1.rollback();

        return judge(stage, seen, "at " + actualLevel);
    }

    private enum CacheWrite { BEFORE_COMMIT, AFTER_COMMIT }

    private static Observation readThroughCache(Stage stage, CacheWrite when) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();
        // Only the script's thread uses the cache, so a plain map is enough.
        Map<Integer, Long> cache = new HashMap<>(Map.of(ALICE, stage.inspect(c -> Accounts.balance(c, ALICE))));

        t1.begin(IsolationLevel.READ_COMMITTED);
        t1.run("UPDATE balance = 999", DirtyReads::setUncommittedBalance);
        Runnable fillCache = () -> {
            cache.put(ALICE, UNCOMMITTED_BALANCE);
            t1.note("cache.put(alice, 999)");
        };
        switch (when) {
            case BEFORE_COMMIT -> fillCache.run();
            case AFTER_COMMIT -> t1.afterCommit(fillCache);
        }
        long seen = cache.get(ALICE);
        t2.note("cache.get(alice) -> " + seen);
        t1.rollback();

        return judge(stage, seen, "through the cache");
    }

    private static Void setUncommittedBalance(Connection c) throws SQLException {
        Accounts.setBalance(c, ALICE, UNCOMMITTED_BALANCE);
        return null;
    }

    private static Observation judge(Stage stage, long seen, String where) throws SQLException {
        long committed = stage.inspect(c -> Accounts.balance(c, ALICE));
        return Observation.of(seen != committed,
                "T2 read " + seen + " " + where + "; the only committed balance is " + committed);
    }
}
