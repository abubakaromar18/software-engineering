package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;
import dev.omar.deadlock.lock.WaitEdge;
import dev.omar.deadlock.lock.WaitKind;
import dev.omar.deadlock.testsupport.StagedDeadlock;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

class InterruptVictimResolverTest {

    private final LockMonitor monitor = new LockMonitor();
    private final TrackedLock lock = monitor.newLock("L");
    private final List<String> log = new ArrayList<>();
    private final InterruptVictimResolver resolver = new InterruptVictimResolver(log::add);

    /** Threads are created in order, so later ones have higher ids. */
    private final Thread older = new Thread(() -> { }, "older");
    private final Thread younger = new Thread(() -> { }, "younger");

    private Deadlock.Participant participant(Thread thread, int locksHeld, WaitKind kind, Thread owner) {
        List<String> held = new ArrayList<>();
        for (int i = 0; i < locksHeld; i++) {
            held.add("held-" + i);
        }
        return new Deadlock.Participant(thread, held, new WaitEdge(thread, lock, kind, owner), thread.threadId());
    }

    @Test
    void prefersTheThreadHoldingFewestLocks() {
        Deadlock d = new Deadlock(List.of(
                participant(older, 1, WaitKind.INTERRUPTIBLE, younger),
                participant(younger, 3, WaitKind.INTERRUPTIBLE, older)));
        assertEquals(Optional.of(older), resolver.selectVictim(d));
    }

    @Test
    void breaksTiesWithTheYoungestThread() {
        Deadlock d = new Deadlock(List.of(
                participant(older, 1, WaitKind.TIMED, younger),
                participant(younger, 1, WaitKind.INTERRUPTIBLE, older)));
        assertEquals(Optional.of(younger), resolver.selectVictim(d));
    }

    @Test
    void neverPicksAnUninterruptibleWaiter() {
        Deadlock d = new Deadlock(List.of(
                participant(older, 5, WaitKind.INTERRUPTIBLE, younger),
                participant(younger, 1, WaitKind.UNINTERRUPTIBLE, older)));
        assertEquals(Optional.of(older), resolver.selectVictim(d));
    }

    @Test
    void reportsWhenNothingCanBeInterrupted() {
        Deadlock d = new Deadlock(List.of(
                participant(older, 1, WaitKind.UNINTERRUPTIBLE, younger),
                participant(younger, 1, WaitKind.UNINTERRUPTIBLE, older)));
        resolver.onDeadlock(d);
        assertEquals(List.of("Cannot resolve: every thread in the cycle waits uninterruptibly"), log);
    }

    @Test
    void interruptingTheVictimReallyBreaksTheDeadlock() throws InterruptedException {
        DeadlockDetector detector = new DeadlockDetector();
        try (StagedDeadlock staged = StagedDeadlock.ring(monitor, "victim", 2)) {
            resolver.onDeadlock(detector.detect(monitor).get(0));

            Thread victim = staged.threads().get(1); // equal holdings, so the youngest
            victim.join(5_000);
            assertTrue(!victim.isAlive(), "victim gave up and exited");
            assertEquals(List.of("Resolving: interrupting \"victim-1\""), log);
            assertEquals(List.of(), detector.detect(monitor), "no cycle left");
        }
    }
}
