package dev.omar.deadlock.lock;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.function.Function;

/**
 * Follows the chain "lock -> owner -> lock that owner waits for -> its owner ..." from one
 * prospective wait.
 *
 * <p>A thread waits for at most one exclusive lock, and an exclusive lock has at most one owner,
 * so every node of the wait-for graph has out-degree at most one. Checking whether one new wait
 * closes a cycle therefore needs no full graph search: walking the chain costs O(chain length).
 */
final class WaitChains {

    private WaitChains() {
    }

    /**
     * @return the edges of the cycle that {@code start} would close by waiting for {@code wanted},
     *         beginning with {@code start}'s own edge; empty if waiting would not deadlock.
     */
    static Optional<List<WaitEdge>> cycleClosedBy(
            Thread start,
            TrackedLock wanted,
            WaitKind kind,
            Function<TrackedLock, Thread> ownerOf,
            Function<Thread, WaitRecord> waitOf) {

        List<WaitEdge> path = new ArrayList<>();
        Set<Thread> visited = new HashSet<>();
        Thread waiter = start;
        TrackedLock lock = wanted;
        WaitKind waitKind = kind;

        while (true) {
            Thread owner = ownerOf.apply(lock);
            if (owner == null || owner == waiter) {
                return Optional.empty(); // free, or a reentrant acquire: no wait at all
            }
            path.add(new WaitEdge(waiter, lock, waitKind, owner));
            if (owner == start) {
                return Optional.of(List.copyOf(path));
            }
            if (!visited.add(owner)) {
                // The chain ran into a cycle that does not include start. start would wait
                // forever behind it, but start is not part of that deadlock, and it must not
                // spin here.
                return Optional.empty();
            }
            WaitRecord next = waitOf.apply(owner);
            if (next == null) {
                return Optional.empty(); // the owner is running, so it will release eventually
            }
            waiter = owner;
            lock = next.lock();
            waitKind = next.kind();
        }
    }
}
