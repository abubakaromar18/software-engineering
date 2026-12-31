package dev.omar.deadlock.lock;

import dev.omar.deadlock.testsupport.Awaits;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertTrue;

class FailFastModeTest {

    private final LockMonitor monitor = new LockMonitor(LockMonitor.Mode.FAIL_FAST);
    private final TrackedLock a = monitor.newLock("A");
    private final TrackedLock b = monitor.newLock("B");

    @Test
    @SuppressWarnings("try") // the Held resources exist only to be closed
    void threadThatWouldCloseTheCycleGetsAnExceptionInsteadOfHanging() throws InterruptedException {
        CountDownLatch t1HoldsA = new CountDownLatch(1);
        CountDownLatch t2HoldsB = new CountDownLatch(1);
        AtomicReference<DeadlockException> refused = new AtomicReference<>();

        Thread t1 = Thread.ofPlatform().name("t1").start(() -> {
            try (TrackedLock.Held held = a.acquire()) {
                t1HoldsA.countDown();
                awaitQuietly(t2HoldsB);
                b.lock(); // blocks behind t2 until t2 backs off
                b.unlock();
            }
        });
        t1HoldsA.await();

        Thread t2 = Thread.ofPlatform().name("t2").start(() -> {
            try (TrackedLock.Held held = b.acquire()) {
                t2HoldsB.countDown();
                Awaits.until("t1 waits for B", () -> monitor.snapshot().waits().containsKey(t1));
                a.lock(); // would close t2 -> t1 -> t2
                a.unlock();
            } catch (DeadlockException e) {
                refused.set(e);
            }
        });

        t2.join(5_000);
        t1.join(5_000);
        DeadlockException e = refused.get();
        List<WaitEdge> cycle = e.cycle();
        assertEquals(2, cycle.size());
        assertSame(t2, cycle.get(0).waiter(), "the cycle starts with the refused wait");
        assertSame(a, cycle.get(0).lock());
        assertSame(t1, cycle.get(1).waiter());
        assertTrue(e.getMessage().contains("\"t2\" -[A, uninterruptible]-> \"t1\""), e.getMessage());
        assertTrue(monitor.snapshot().owners().isEmpty(), "both threads released everything");
        assertTrue(monitor.snapshot().waits().isEmpty());
    }

    private static void awaitQuietly(CountDownLatch latch) {
        try {
            latch.await();
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new AssertionError(e);
        }
    }

    @Test
    void plainContentionIsNeverRefused() throws InterruptedException {
        AtomicReference<Throwable> failure = new AtomicReference<>();
        Runnable work = () -> {
            try {
                for (int i = 0; i < 2_000; i++) {
                    a.lock();
                    b.lock(); // consistent order: contention but no cycle
                    b.unlock();
                    a.unlock();
                }
            } catch (RuntimeException e) {
                failure.set(e);
            }
        };
        Thread x = Thread.ofPlatform().start(work);
        Thread y = Thread.ofPlatform().start(work);
        x.join();
        y.join();
        assertNull(failure.get());
    }
}
