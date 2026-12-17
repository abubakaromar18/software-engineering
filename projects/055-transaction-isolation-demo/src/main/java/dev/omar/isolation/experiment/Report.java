package dev.omar.isolation.experiment;

import dev.omar.isolation.interleave.Timeline;
import java.util.List;

/** An experiment together with what happened when it ran. */
public record Report(Experiment experiment, Observation observation, List<Timeline.Event> timeline) {

    public boolean asExpected() {
        return observation.verdict() == experiment.expected();
    }
}
