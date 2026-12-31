package dev.omar.deadlock.testsupport;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;

import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CountDownLatch;

/**
 * A real, reproducible deadlock among {@code n} threads: thread i takes lock i, everyone meets at
 * a latch, then thread i asks for lock (i + 1) mod n. Waits are interruptible so {@link #close()}
 * can always clean up.
 */
public final class StagedDeadlock implements AutoCloseable {

    private final List<Thread> threads;
    private final List<TrackedLock> locks;

    private StagedDeadlock(List<Thread> threads, List<TrackedLock> locks) {
        this.threads = List.copyOf(threads);
        this.locks = List.copyOf(locks);
    }

    /** Starts the ring and returns once every thread is truly blocked. */
    @SuppressWarnings("try") // the Held resources exist only to be closed
    public static StagedDeadlock ring(LockMonitor monitor, String prefix, int n) {
        List<TrackedLock> locks = new ArrayList<>();
        for (int i = 0; i < n; i++) {
            locks.add(monitor.newLock(prefix + "-lock-" + i));
        }
        CountDownLatch allHoldFirst = new CountDownLatch(n);
        List<Thread> threads = new ArrayList<>();
        for (int i = 0; i < n; i++) {
            TrackedLock first = locks.get(i);
            TrackedLock second = locks.get((i + 1) % n);
            threads.add(Thread.ofPlatform().name(prefix + "-" + i).daemon(true).start(() -> {
                try (TrackedLock.Held a = first.acquireInterruptibly()) {
                    allHoldFirst.countDown();
                    allHoldFirst.await();
                    try (TrackedLock.Held b = second.acquireInterruptibly()) {
                        throw new AssertionError("a deadlocked thread acquired its second lock");
                    }
                } catch (InterruptedException e) {
                    // cleanup path: the test is done with this deadlock
                }
            }));
        }
        StagedDeadlock staged = new StagedDeadlock(threads, locks);
        Awaits.until(n + " threads deadlocked", () -> monitor.snapshot().waits().keySet().containsAll(threads)
                && threads.stream().allMatch(Awaits::isParked));
        return staged;
    }

    public List<Thread> threads() {
        return threads;
    }

    public List<TrackedLock> locks() {
        return locks;
    }

    @Override
    public void close() {
        threads.forEach(Thread::interrupt);
        try {
            for (Thread thread : threads) {
                if (!thread.join(Duration.ofSeconds(5))) {
                    throw new AssertionError(thread.getName() + " did not exit after interrupt");
                }
            }
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new AssertionError("interrupted while cleaning up a staged deadlock", e);
        }
    }
}
