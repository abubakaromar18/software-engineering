package dev.omar.isolation.report;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import dev.omar.isolation.experiment.Anomaly;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Observation;
import dev.omar.isolation.experiment.Report;
import dev.omar.isolation.experiment.Verdict;
import dev.omar.isolation.interleave.Timeline.Event;
import java.util.List;
import org.junit.jupiter.api.Test;

class ReportingTest {

    @Test
    void timelinePutsEachSessionInItsOwnColumn() {
        Observation observation = Observation.of(true, "it broke");
        Experiment experiment = new Experiment(
                Anomaly.LOST_UPDATE, "naive", "no defence", Verdict.ANOMALY, stage -> observation);
        Report report = new Report(experiment, observation,
                List.of(new Event("T1", "BEGIN"), new Event("T2", "COMMIT")));

        assertEquals("""
                lost-update/naive
                no defence

                  T1                              | T2
                  ------------------------------  | ------------------------------
                  BEGIN                           |
                                                  | COMMIT

                ANOMALY: it broke
                """, TimelineView.render(report));
    }

    @Test
    void tableColumnsFitTheirLongestCell() {
        TextTable table = new TextTable("A", "LONG");
        table.addRow("wide cell", "x");
        assertEquals("""
                A          LONG
                wide cell  x
                """, table.render());
        assertThrows(IllegalArgumentException.class, () -> table.addRow("only one"));
    }
}
