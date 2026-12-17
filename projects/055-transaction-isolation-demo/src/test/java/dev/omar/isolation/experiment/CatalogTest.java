package dev.omar.isolation.experiment;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.interleave.Timeline.Event;
import dev.omar.isolation.testsupport.TestLab;
import java.sql.SQLException;
import java.util.EnumSet;
import java.util.List;
import java.util.Set;
import java.util.stream.Collectors;
import java.util.stream.Stream;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.Arguments;
import org.junit.jupiter.params.provider.CsvSource;
import org.junit.jupiter.params.provider.MethodSource;

class CatalogTest {
    private static LabDatabase database;

    @BeforeAll
    static void open() throws SQLException {
        database = TestLab.open();
    }

    @AfterAll
    static void close() throws SQLException {
        if (database != null) {
            database.close();
        }
    }

    static Stream<Arguments> experiments() {
        return Catalog.all().stream().map(experiment -> Arguments.of(experiment.id(), experiment));
    }

    @ParameterizedTest(name = "{0}")
    @MethodSource("experiments")
    void postgresBehavesAsDocumented(String id, Experiment experiment) throws SQLException {
        Report report = new Laboratory(database).run(experiment);
        assertEquals(experiment.expected(), report.observation().verdict(), report.observation()::evidence);
    }

    /** A scripted interleaving must give the same timeline every time, not just the same verdict. */
    @ParameterizedTest(name = "{0}")
    @MethodSource("experiments")
    void timelinesAreReproducible(String id, Experiment experiment) throws SQLException {
        Laboratory laboratory = new Laboratory(database);
        List<Event> first = laboratory.run(experiment).timeline();
        for (int i = 0; i < 3; i++) {
            assertEquals(first, laboratory.run(experiment).timeline());
        }
    }

    /** "Prevented" is only convincing if it happened for the reason the experiment claims. */
    @ParameterizedTest(name = "{0} shows \"{1}\"")
    @CsvSource({
            "lost-update/repeatable-read,       ERROR 40001",
            "lost-update/version-check,         no longer at version 1",
            "lost-update/select-for-update,     waits for a lock",
            "lost-update/atomic-update,         waits for a lock",
            "non-repeatable-read/select-for-share, waits for a lock",
            "write-skew/serializable,           ERROR 40001",
            "write-skew/select-for-update,      continues: SELECT on_call doctors FOR UPDATE -> [Ben]",
            "double-booking/serializable,       ERROR 40001",
            "double-booking/lock-parent-row,    waits for a lock",
            "double-booking/exclusion-constraint, ERROR 23P01"})
    void defenceWorksThroughTheStatedMechanism(String id, String expectedText) throws SQLException {
        Report report = new Laboratory(database).run(Catalog.find(id).orElseThrow());
        assertTrue(report.timeline().stream()
                        .anyMatch(event -> event.session().equals("T2") && event.text().contains(expectedText)),
                () -> report.timeline().toString());
    }

    @Test
    void everyAnomalyIsBothReproducedAndPrevented() {
        for (Anomaly anomaly : Anomaly.values()) {
            Set<Verdict> verdicts = Catalog.all().stream()
                    .filter(experiment -> experiment.anomaly() == anomaly)
                    .map(Experiment::expected).collect(Collectors.toSet());
            assertEquals(EnumSet.allOf(Verdict.class), verdicts, anomaly::title);
        }
    }

    @Test
    void idsAreUnique() {
        assertEquals(Catalog.all().size(), Catalog.all().stream().map(Experiment::id).distinct().count());
    }
}
