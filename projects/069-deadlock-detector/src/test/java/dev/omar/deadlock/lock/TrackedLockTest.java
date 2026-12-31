package dev.omar.deadlock.lock;

import dev.omar.deadlock.testsupport.Awaits;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.util.Map;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TrackedLockTest {

    private final LockMonitor monitor = new LockMonitor();
    private final TrackedLock lock = monitor.newLock("L");

    @Test
    void recordsOwnerAndClearsItOnFinalUnlock() {
        lock.lock();
        lock.lock(); // reentrant
        assertEquals(2, lock.holdCount());
        assertEquals(Map.of(lock, Thread.currentThread()), monitor.snapshot().owners());

        lock.unlock();
        assertSame(Thread.currentThread(), monitor.snapshot().owners().get(lock), "still held once");
        lock.unlock();
        assertTrue(monitor.snapshot().owners().isEmpty());
    }

    @Test
    void reentrantAcquireNeverRecordsAWait() {
        lock.lock();
        try {
            lock.lock();
            lock.unlock();
            assertTrue(monitor.snapshot().waits().isEmpty());
        } finally {
            lock.unlock();
        }
    }

    @Test
    void unlockWithoutHoldingFailsAndChangesNothing() {
        assertThrows(IllegalMonitorStateException.class, lock::unlock);
        assertTrue(monitor.snapshot().owners().isEmpty());
    }

    @Test
    void recordsWaiterWhileBlocked() throws InterruptedException {
        lock.lock();
        Thread waiter = Thread.ofPlatform().name("waiter").start(lock::lock);
        try {
            Awaits.until("waiter blocked", () -> Awaits.isParked(waiter));
            WaitRecord wait = monitor.snapshot().waits().get(waiter);
            assertSame(lock, wait.lock());
            assertEquals(WaitKind.UNINTERRUPTIBLE, wait.kind());
            assertEquals(1, monitor.snapshot().edges().size());
        } finally {
            lock.unlock();
        }
        waiter.join();
        assertTrue(monitor.snapshot().waits().isEmpty(), "wait cleared once acquired");
        assertSame(waiter, monitor.snapshot().owners().get(lock), "the waiter (now finished) still holds it");
    }

    @Test
    void timedOutTryLockClearsItsWait() throws InterruptedException {
        lock.lock();
        AtomicBoolean result = new AtomicBoolean(true);
        Thread other = Thread.ofPlatform().start(() -> {
            try {
                result.set(lock.tryLock(Duration.ofMillis(30)));
            } catch (InterruptedException e) {
                throw new AssertionError(e);
            }
        });
        other.join();
        lock.unlock();
        assertFalse(result.get());
        assertTrue(monitor.snapshot().waits().isEmpty());
    }

    @Test
    void tryLockWithZeroTimeoutDoesNotWait() throws InterruptedException {
        lock.lock();
        AtomicBoolean result = new AtomicBoolean(true);
        Thread other = Thread.ofPlatform().start(() -> {
            try {
                result.set(lock.tryLock(Duration.ZERO) || lock.tryLock());
            } catch (InterruptedException e) {
                throw new AssertionError(e);
            }
        });
        other.join();
        lock.unlock();
        assertFalse(result.get());
    }

    @Test
    void interruptedWaitIsAbandonedCleanly() throws InterruptedException {
        lock.lock();
        AtomicReference<Throwable> thrown = new AtomicReference<>();
        Thread waiter = Thread.ofPlatform().start(() -> {
            try {
                lock.lockInterruptibly();
            } catch (InterruptedException e) {
                thrown.set(e);
            }
        });
        Awaits.until("waiter blocked", () -> Awaits.isParked(waiter));
        assertEquals(WaitKind.INTERRUPTIBLE, monitor.snapshot().waits().get(waiter).kind());

        waiter.interrupt();
        waiter.join();
        lock.unlock();
        assertInstanceOf(InterruptedException.class, thrown.get());
        assertTrue(monitor.snapshot().waits().isEmpty());
    }

    @Test
    void lockInterruptiblyHonoursPendingInterrupt() {
        Thread.currentThread().interrupt();
        assertThrows(InterruptedException.class, lock::lockInterruptibly);
        assertFalse(Thread.currentThread().isInterrupted(), "flag consumed, as in ReentrantLock");
        assertTrue(monitor.snapshot().owners().isEmpty());
    }

    @Test
    void heldUnlocksExactlyOnceEvenIfClosedTwice() {
        lock.lock(); // outer hold that must survive
        TrackedLock.Held held = lock.acquire();
        held.close();
        held.close();
        assertEquals(1, lock.holdCount());
        lock.unlock();
    }

    @Test
    void waitIdsAreUniquePerWaitEpisode() throws InterruptedException {
        CountDownLatch release = new CountDownLatch(1);
        Thread holder = Thread.ofPlatform().start(() -> {
            lock.lock();
            try {
                release.await();
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
            } finally {
                lock.unlock();
            }
        });
        Awaits.until("holder owns lock", () -> monitor.snapshot().owners().containsKey(lock));

        long first = waitIdOfOneShotWaiter();
        long second = waitIdOfOneShotWaiter();
        assertTrue(second > first);
        release.countDown();
        holder.join();
    }

    private long waitIdOfOneShotWaiter() throws InterruptedException {
        AtomicReference<Long> id = new AtomicReference<>();
        Thread waiter = Thread.ofPlatform().start(() -> {
            try {
                lock.lockInterruptibly();
                lock.unlock();
            } catch (InterruptedException e) {
                // expected: we interrupt it below
            }
        });
        Awaits.until("waiter blocked", () -> monitor.snapshot().waits().containsKey(waiter));
        id.set(monitor.snapshot().waits().get(waiter).waitId());
        waiter.interrupt();
        waiter.join();
        return id.get();
    }

    @Test
    void rejectsBlankNames() {
        assertThrows(IllegalArgumentException.class, () -> monitor.newLock(" "));
        assertThrows(NullPointerException.class, () -> monitor.newLock(null));
    }
}
