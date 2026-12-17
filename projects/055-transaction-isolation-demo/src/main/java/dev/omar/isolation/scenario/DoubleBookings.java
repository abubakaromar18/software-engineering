package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.DOUBLE_BOOKING;
import static dev.omar.isolation.experiment.Verdict.ANOMALY;
import static dev.omar.isolation.experiment.Verdict.PREVENTED;

import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.SqlStates;
import dev.omar.isolation.db.SqlWork;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.interleave.Pending;
import dev.omar.isolation.interleave.Session;
import dev.omar.isolation.interleave.Stage;
import dev.omar.isolation.scenario.Bookings.Slot;
import java.sql.SQLException;
import java.util.List;

/**
 * Ada wants the boardroom from 10 to 12 and Ben from 11 to 13. Each transaction checks that the room
 * is free and then inserts. The row each of them should have noticed did not exist when it looked.
 */
public final class DoubleBookings {
    private static final int BOARDROOM = 1;
    private static final Slot ADA_SLOT = new Slot(10, 12);
    private static final Slot BEN_SLOT = new Slot(11, 13);

    /** Counts the bookings in the way, with or without locking them. */
    @FunctionalInterface
    private interface FreeCheck {
        SqlWork<Long> forSlot(Slot slot);
    }

    private DoubleBookings() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(DOUBLE_BOOKING, "repeatable-read", "REPEATABLE READ", ANOMALY,
                        stage -> checkThenInsert(stage, IsolationLevel.REPEATABLE_READ, "SELECT count(*)",
                                slot -> c -> Bookings.countOverlapping(c, BOARDROOM, slot))),
                new Experiment(DOUBLE_BOOKING, "select-for-update",
                        "READ COMMITTED, locking the clashing rows: there are none to lock", ANOMALY,
                        stage -> checkThenInsert(stage, IsolationLevel.READ_COMMITTED, "SELECT id FOR UPDATE",
                                slot -> c -> Bookings.lockOverlapping(c, BOARDROOM, slot))),
                new Experiment(DOUBLE_BOOKING, "serializable",
                        "SERIALIZABLE with retry: what was searched is tracked, not just rows", PREVENTED,
                        stage -> checkThenInsert(stage, IsolationLevel.SERIALIZABLE, "SELECT count(*)",
                                slot -> c -> Bookings.countOverlapping(c, BOARDROOM, slot))),
                new Experiment(DOUBLE_BOOKING, "lock-parent-row",
                        "READ COMMITTED, locking the room before checking", PREVENTED,
                        stage -> lockRoomThenInsert(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(DOUBLE_BOOKING, "lock-parent-row-stale-snapshot",
                        "the same lock at REPEATABLE READ: the snapshot predates the wait", ANOMALY,
                        stage -> lockRoomThenInsert(stage, IsolationLevel.REPEATABLE_READ)),
                new Experiment(DOUBLE_BOOKING, "exclusion-constraint",
                        "READ COMMITTED, rule enforced by the database", PREVENTED,
                        DoubleBookings::insertGuarded));
    }

    private static Observation checkThenInsert(Stage stage, IsolationLevel level, String checkLabel,
                                               FreeCheck check) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        long inAdasWay = t1.run(checkLabel + " in " + ADA_SLOT, check.forSlot(ADA_SLOT));
        t2.begin(level);
        long inBensWay = t2.run(checkLabel + " in " + BEN_SLOT, check.forSlot(BEN_SLOT));
        insertIfFree(t1, "Ada", ADA_SLOT, inAdasWay);
        insertIfFree(t2, "Ben", BEN_SLOT, inBensWay);
        t1.commit();

        if (t2.attemptCommit().lostConflict()) {
            t2.note("(conflict: run the transaction again)");
            t2.begin(level);
            insertIfFree(t2, "Ben", BEN_SLOT,
                    t2.run(checkLabel + " in " + BEN_SLOT, check.forSlot(BEN_SLOT)));
            t2.commit();
        }

        return judge(stage);
    }

    private static Observation lockRoomThenInsert(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();
        String lockLabel = "SELECT room FOR UPDATE";
        SqlWork<Void> lockRoom = c -> {
            Bookings.lockRoom(c, BOARDROOM);
            return null;
        };

        t1.begin(level);
        t1.run(lockLabel, lockRoom);
        t2.begin(level);
        Pending<Void> blockedLock = t2.start(lockLabel, lockRoom).awaitBlocked();
        checkAndInsert(t1, "Ada", ADA_SLOT);
        t1.commit();
        blockedLock.result().orThrow();
        checkAndInsert(t2, "Ben", BEN_SLOT);
        t2.commit();

        return judge(stage);
    }

    private static Observation insertGuarded(Stage stage) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(IsolationLevel.READ_COMMITTED);
        t1.run("INSERT Ada " + ADA_SLOT, c -> {
            Bookings.insertGuarded(c, BOARDROOM, ADA_SLOT, "Ada");
            return null;
        });
        t2.begin(IsolationLevel.READ_COMMITTED);
        Pending<Void> blockedInsert = t2.<Void>start("INSERT Ben " + BEN_SLOT, c -> {
            Bookings.insertGuarded(c, BOARDROOM, BEN_SLOT, "Ben");
            return null;
        }).awaitBlocked();
        t1.commit();

        if (blockedInsert.result().failedWith(SqlStates.EXCLUSION_VIOLATION)) {
            t2.rollback();
            t2.note("(Ben is told the room is taken)");
        } else {
            t2.commit();
        }

        return judge(stage);
    }

    private static void checkAndInsert(Session session, String who, Slot slot) throws SQLException {
        long inTheWay = session.run("SELECT count(*) in " + slot, c ->
                Bookings.countOverlapping(c, BOARDROOM, slot));
        insertIfFree(session, who, slot, inTheWay);
    }

    private static void insertIfFree(Session session, String who, Slot slot, long inTheWay) throws SQLException {
        if (inTheWay > 0) {
            session.note("(" + who + " is told the room is taken)");
            return;
        }
        session.run("INSERT " + who + " " + slot, c -> {
            Bookings.insert(c, BOARDROOM, slot, who);
            return null;
        });
    }

    private static Observation judge(Stage stage) throws SQLException {
        long clashes = stage.inspect(Bookings::overlappingPairs);
        return Observation.of(clashes > 0, "bookings: " + stage.inspect(Bookings::holders));
    }
}
