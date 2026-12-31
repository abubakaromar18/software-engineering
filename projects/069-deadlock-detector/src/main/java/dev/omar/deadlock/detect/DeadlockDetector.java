package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.Snapshot;
import dev.omar.deadlock.lock.WaitEdge;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.function.Function;
import java.util.stream.Collectors;

/**
 * Finds every deadlock in a {@link Snapshot}: build the wait-for graph, find its cycles, and
 * attach the lock details to each edge. Stateless and side-effect free.
 */
public final class DeadlockDetector {

    public List<Deadlock> detect(LockMonitor monitor) {
        return detect(monitor.snapshot());
    }

    public List<Deadlock> detect(Snapshot snapshot) {
        Map<Thread, WaitEdge> edgeByWaiter = snapshot.edges().stream()
                .collect(Collectors.toMap(WaitEdge::waiter, Function.identity()));

        List<Deadlock> deadlocks = new ArrayList<>();
        for (List<Thread> cycle : snapshot.waitForGraph().cycles()) {
            List<Deadlock.Participant> participants = new ArrayList<>();
            for (Thread thread : rotateToLowestId(cycle)) {
                long waitId = snapshot.waits().get(thread).waitId();
                participants.add(new Deadlock.Participant(thread, snapshot.heldBy(thread), edgeByWaiter.get(thread), waitId));
            }
            deadlocks.add(new Deadlock(participants));
        }
        deadlocks.sort(Comparator.comparingLong(d -> d.threads().get(0).threadId()));
        return deadlocks;
    }

    /** Same cycle, same output: start at the lowest thread id, keep the edge order. */
    private static List<Thread> rotateToLowestId(List<Thread> cycle) {
        int start = 0;
        for (int i = 1; i < cycle.size(); i++) {
            if (cycle.get(i).threadId() < cycle.get(start).threadId()) {
                start = i;
            }
        }
        List<Thread> rotated = new ArrayList<>(cycle.size());
        for (int i = 0; i < cycle.size(); i++) {
            rotated.add(cycle.get((start + i) % cycle.size()));
        }
        return rotated;
    }
}
