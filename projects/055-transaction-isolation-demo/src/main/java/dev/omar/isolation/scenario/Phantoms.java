package dev.omar.isolation.scenario;

import static dev.omar.isolation.experiment.Anomaly.PHANTOM;
import static dev.omar.isolation.experiment.Verdict.ANOMALY;
import static dev.omar.isolation.experiment.Verdict.PREVENTED;

import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.interleave.Session;
import dev.omar.isolation.interleave.Stage;
import dev.omar.isolation.scenario.Bookings.Slot;
import java.sql.SQLException;
import java.util.List;

/** T1 counts the bookings of a room twice. T2 adds one in between. */
public final class Phantoms {
    private static final int BOARDROOM = 1;
    private static final Slot WORKING_DAY = new Slot(9, 17);

    private Phantoms() {
    }

    public static List<Experiment> experiments() {
        return List.of(
                new Experiment(PHANTOM, "read-committed",
                        "READ COMMITTED: each statement gets a new snapshot", ANOMALY,
                        stage -> countTwice(stage, IsolationLevel.READ_COMMITTED)),
                new Experiment(PHANTOM, "repeatable-read",
                        "REPEATABLE READ: stricter in PostgreSQL than the SQL standard asks", PREVENTED,
                        stage -> countTwice(stage, IsolationLevel.REPEATABLE_READ)));
    }

    private static Observation countTwice(Stage stage, IsolationLevel level) throws SQLException {
        Session t1 = stage.t1();
        Session t2 = stage.t2();

        t1.begin(level);
        long first = t1.run("SELECT count(*) of bookings", c ->
                Bookings.countOverlapping(c, BOARDROOM, WORKING_DAY));
        t2.begin(IsolationLevel.READ_COMMITTED);
        t2.run("INSERT booking 10-11", c -> {
            Bookings.insert(c, BOARDROOM, new Slot(10, 11), "Ben");
            return null;
        });
        t2.commit();
        long second = t1.run("SELECT count(*) of bookings", c ->
                Bookings.countOverlapping(c, BOARDROOM, WORKING_DAY));
        t1.commit();

        return Observation.of(first != second, "T1 counted " + first + " bookings, then " + second);
    }
}
