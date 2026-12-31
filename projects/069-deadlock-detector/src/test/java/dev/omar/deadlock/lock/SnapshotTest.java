package dev.omar.deadlock.lock;

import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** Pure tests on hand-built snapshots: no threads need to run, so every shape of graph is easy to set up. */
class SnapshotTest {

    private final LockMonitor monitor = new LockMonitor();
    private final TrackedLock a = monitor.newLock("A");
    private final TrackedLock b = monitor.newLock("B");
    private final TrackedLock c = monitor.newLock("C");
    private final Thread t1 = new Thread(() -> { }, "t1");
    private final Thread t2 = new Thread(() -> { }, "t2");
    private final Thread t3 = new Thread(() -> { }, "t3");

    private static WaitRecord waitFor(TrackedLock lock) {
        return new WaitRecord(lock, WaitKind.UNINTERRUPTIBLE, 1);
    }

    @Test
    void edgesSkipWaitsOnFreeLocks() {
        Snapshot s = new Snapshot(Map.of(a, t1), Map.of(t2, waitFor(a), t3, waitFor(c)));
        assertEquals(List.of(new WaitEdge(t2, a, WaitKind.UNINTERRUPTIBLE, t1)), s.edges());
    }

    @Test
    void heldByIsSortedByName() {
        Snapshot s = new Snapshot(Map.of(c, t1, a, t1, b, t2), Map.of());
        assertEquals(List.of("A", "C"), s.heldBy(t1));
        assertEquals(List.of(), s.heldBy(t3));
    }

    @Test
    void detectsTheCycleAWaitWouldClose() {
        // t1 holds A, t2 holds B and waits for A. t1 asking for B closes the cycle.
        Snapshot s = new Snapshot(Map.of(a, t1, b, t2), Map.of(t2, waitFor(a)));
        Optional<List<WaitEdge>> cycle = s.cycleClosedBy(t1, b, WaitKind.INTERRUPTIBLE);
        assertEquals(List.of(
                new WaitEdge(t1, b, WaitKind.INTERRUPTIBLE, t2),
                new WaitEdge(t2, a, WaitKind.UNINTERRUPTIBLE, t1)), cycle.orElseThrow());
    }

    @Test
    void waitingBehindARunningOwnerIsSafe() {
        Snapshot s = new Snapshot(Map.of(a, t1, b, t2), Map.of());
        assertTrue(s.cycleClosedBy(t1, b, WaitKind.UNINTERRUPTIBLE).isEmpty());
    }

    @Test
    void reentrantRequestIsNotACycle() {
        Snapshot s = new Snapshot(Map.of(a, t1), Map.of());
        assertTrue(s.cycleClosedBy(t1, a, WaitKind.UNINTERRUPTIBLE).isEmpty());
    }

    @Test
    void chainIntoSomeoneElsesDeadlockTerminatesAndIsNotOurCycle() {
        // t2 and t3 are deadlocked with each other. t1 waiting for B joins the queue behind them
        // but closes no cycle of its own, and the walk must not loop around t2 <-> t3 forever.
        Snapshot s = new Snapshot(Map.of(b, t2, c, t3), Map.of(t2, waitFor(c), t3, waitFor(b)));
        assertTrue(s.cycleClosedBy(t1, b, WaitKind.UNINTERRUPTIBLE).isEmpty());
    }

    @Test
    void snapshotIsImmutableCopy() {
        Map<TrackedLock, Thread> owners = new java.util.HashMap<>(Map.of(a, t1));
        Snapshot s = new Snapshot(owners, Map.of());
        owners.clear();
        assertEquals(Map.of(a, t1), s.owners());
    }
}
