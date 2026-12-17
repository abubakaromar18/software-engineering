package dev.omar.isolation.experiment;

import java.util.Locale;

/**
 * One anomaly tried against one defence.
 *
 * @param technique short kebab-case name of the defence, unique within the anomaly
 * @param summary   the defence in words
 * @param expected  what PostgreSQL should do; the measured verdict is compared with it
 */
public record Experiment(Anomaly anomaly, String technique, String summary, Verdict expected, Script script) {

    /** Identifier used on the command line, for example {@code lost-update/select-for-update}. */
    public String id() {
        return anomaly.name().toLowerCase(Locale.ROOT).replace('_', '-') + "/" + technique;
    }
}
