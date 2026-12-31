package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;
import dev.omar.deadlock.lock.WaitKind;
import dev.omar.deadlock.testsupport.Awaits;
import dev.omar.deadlock.testsupport.StagedDeadlock;
import org.junit.jupiter.api.Test;

import java.lang.management.ManagementFactory;
import java.lang.management.ThreadMXBean;
import java.util.Arrays;
import java.util.List;
import java.util.Set;
import java.util.stream.Collectors;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

class DeadlockDetectorTest {

    private final LockMonitor monitor = new LockMonitor();
    private final DeadlockDetector detector = new DeadlockDetector();

    @Test
    void findsTwoThreadDeadlockWithLockDetails() throws InterruptedException {
        try (StagedDeadlock staged = StagedDeadlock.ring(monitor, "pair", 2)) {
            List<Deadlock> found = detector.detect(monitor);

            assertEquals(1, found.size());
            Deadlock deadlock = found.get(0);
            assertEquals(staged.threads(), deadlock.threads(), "lowest id first, in cycle order");

            Deadlock.Participant first = deadlock.participants().get(0);
            assertEquals(List.of("pair-lock-0"), first.heldLocks());
            assertEquals("pair-lock-1", first.waitingFor().lock().name());
            assertEquals(WaitKind.INTERRUPTIBLE, first.waitingFor().kind());
            assertEquals(staged.threads().get(1), first.waitingFor().owner());
            assertFalse(deadlock.resolvesByTimeout());

            String report = deadlock.describe();
            assertTrue(report.startsWith("Deadlock detected (2 threads):"), report);
            assertTrue(report.contains("\"pair-0\""), report);
            assertTrue(report.contains("holds [pair-lock-1] and waits for pair-lock-0 (interruptible), held by \"pair-0\""), report);
        }
    }

    @Test
    void findsThreeThreadRingButNotTheThreadQueuedBehindIt() throws InterruptedException {
        try (StagedDeadlock staged = StagedDeadlock.ring(monitor, "ring", 3)) {
            TrackedLock contested = staged.locks().get(0);
            Thread bystander = Thread.ofPlatform().name("bystander").daemon(true).start(() -> {
                try {
                    contested.lockInterruptibly();
                    contested.unlock();
                } catch (InterruptedException e) {
                    // cleanup path
                }
            });
            Awaits.until("bystander queued", () -> Awaits.isParked(bystander));

            List<Deadlock> found = detector.detect(monitor);
            assertEquals(1, found.size());
            assertEquals(Set.copyOf(staged.threads()), Set.copyOf(found.get(0).threads()));
            assertFalse(found.get(0).threads().contains(bystander));
            assertEquals(4, monitor.snapshot().edges().size(), "bystander is still an edge, just not in the cycle");

            bystander.interrupt();
            bystander.join();
        }
    }

    @Test
    void findsTwoIndependentDeadlocks() throws InterruptedException {
        try (StagedDeadlock left = StagedDeadlock.ring(monitor, "left", 2);
             StagedDeadlock right = StagedDeadlock.ring(monitor, "right", 2)) {
            List<Deadlock> found = detector.detect(monitor);
            assertEquals(2, found.size());
            assertEquals(Set.copyOf(left.threads()), Set.copyOf(found.get(0).threads()));
            assertEquals(Set.copyOf(right.threads()), Set.copyOf(found.get(1).threads()));
        }
    }

    @Test
    void contentionWithoutCycleIsNotADeadlock() throws InterruptedException {
        TrackedLock lock = monitor.newLock("busy");
        lock.lock();
        Thread waiter = Thread.ofPlatform().daemon(true).start(lock::lock);
        try {
            Awaits.until("waiter blocked", () -> Awaits.isParked(waiter));
            assertEquals(List.of(), detector.detect(monitor));
        } finally {
            lock.unlock();
        }
        waiter.join();
    }

    @Test
    void agreesWithTheJvmsOwnDetector() throws InterruptedException {
        ThreadMXBean jvm = ManagementFactory.getThreadMXBean();
        try (StagedDeadlock staged = StagedDeadlock.ring(monitor, "jvm", 3)) {
            Set<Long> ours = detector.detect(monitor).get(0).threads().stream()
                    .map(Thread::threadId).collect(Collectors.toSet());

            long[] deadlocked = jvm.findDeadlockedThreads(); // covers ReentrantLock ("ownable synchronizers")
            assertNotNull(deadlocked);
            Set<Long> theirs = Arrays.stream(deadlocked).boxed()
                    .filter(id -> staged.threads().stream().anyMatch(t -> t.threadId() == id))
                    .collect(Collectors.toSet());
            assertEquals(theirs, ours);
        }
    }
}
