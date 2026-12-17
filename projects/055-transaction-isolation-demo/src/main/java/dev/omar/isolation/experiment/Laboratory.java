package dev.omar.isolation.experiment;

import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.interleave.Stage;
import java.sql.SQLException;

/** Runs experiments, each on fresh data and fresh connections. */
public final class Laboratory {
    private final LabDatabase database;

    public Laboratory(LabDatabase database) {
        this.database = database;
    }

    public Report run(Experiment experiment) throws SQLException {
        database.reset();
        try (Stage stage = new Stage(database)) {
            Observation observation = experiment.script().run(stage);
            return new Report(experiment, observation, stage.timeline().events());
        }
    }
}
