package dev.omar.isolation.experiment;

import dev.omar.isolation.interleave.Stage;
import java.sql.SQLException;

/** A fixed interleaving of two transactions, ending with a measurement of what happened. */
@FunctionalInterface
public interface Script {
    Observation run(Stage stage) throws SQLException;
}
