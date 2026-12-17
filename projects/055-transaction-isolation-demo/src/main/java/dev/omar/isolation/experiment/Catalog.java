package dev.omar.isolation.experiment;

import dev.omar.isolation.scenario.DirtyReads;
import dev.omar.isolation.scenario.DoubleBookings;
import dev.omar.isolation.scenario.LostUpdates;
import dev.omar.isolation.scenario.NonRepeatableReads;
import dev.omar.isolation.scenario.Phantoms;
import dev.omar.isolation.scenario.WriteSkews;
import java.util.List;
import java.util.Optional;
import java.util.stream.Stream;

/** Every experiment, in presentation order. */
public final class Catalog {
    private static final List<Experiment> ALL = Stream.of(
            DirtyReads.experiments(),
            NonRepeatableReads.experiments(),
            Phantoms.experiments(),
            LostUpdates.experiments(),
            WriteSkews.experiments(),
            DoubleBookings.experiments()).flatMap(List::stream).toList();

    private Catalog() {
    }

    public static List<Experiment> all() {
        return ALL;
    }

    public static Optional<Experiment> find(String id) {
        return ALL.stream().filter(experiment -> experiment.id().equals(id)).findFirst();
    }
}
