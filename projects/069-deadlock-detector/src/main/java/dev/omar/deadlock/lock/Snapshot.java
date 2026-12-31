package dev.omar.deadlock.lock;

import dev.omar.deadlock.graph.WaitForGraph;

import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.stream.Stream;

/**
 * An immutable, consistent picture of who holds which tracked lock and who waits for which.
 *
 * <p>Analysis always runs on a snapshot, never on live state, so the detector never races
 * with the threads it is watching.
 *
 * @param owners the owner of every currently held lock
 * @param waits  the lock every blocked thread is waiting for
 */
public record Snapshot(Map<TrackedLock, Thread> owners, Map<Thread, WaitRecord> waits) {

    private static final Comparator<Thread> BY_ID = Comparator.comparingLong(Thread::threadId);

    public Snapshot {
        owners = Map.copyOf(owners);
        waits = Map.copyOf(waits);
    }

    /** Names of the locks {@code thread} holds, sorted for stable output. */
    public List<String> heldBy(Thread thread) {
        return owners.entrySet().stream()
                .filter(entry -> entry.getValue() == thread)
                .map(entry -> entry.getKey().name())
                .sorted()
                .toList();
    }

    /** Every wait that is blocked by another thread, ordered by waiter id. Waits on free locks are omitted. */
    public List<WaitEdge> edges() {
        return waits.entrySet().stream()
                .sorted(Map.Entry.comparingByKey(BY_ID))
                .flatMap(entry -> {
                    Thread waiter = entry.getKey();
                    WaitRecord wait = entry.getValue();
                    Thread owner = owners.get(wait.lock());
                    return owner == null || owner == waiter
                            ? Stream.<WaitEdge>empty()
                            : Stream.of(new WaitEdge(waiter, wait.lock(), wait.kind(), owner));
                })
                .toList();
    }

    /** The thread-to-thread wait-for graph. */
    public WaitForGraph<Thread> waitForGraph() {
        WaitForGraph<Thread> graph = new WaitForGraph<>();
        for (WaitEdge edge : edges()) {
            graph.addEdge(edge.waiter(), edge.owner());
        }
        return graph;
    }

    /** Would {@code thread} deadlock by starting to wait for {@code lock} now? Returns the cycle if so. */
    public Optional<List<WaitEdge>> cycleClosedBy(Thread thread, TrackedLock lock, WaitKind kind) {
        return WaitChains.cycleClosedBy(thread, lock, kind, owners::get, waits::get);
    }
}
