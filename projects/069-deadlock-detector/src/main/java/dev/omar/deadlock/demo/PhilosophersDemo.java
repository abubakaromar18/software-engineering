package dev.omar.deadlock.demo;

import dev.omar.deadlock.lock.DeadlockException;
import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;

import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.concurrent.BrokenBarrierException;
import java.util.concurrent.CyclicBarrier;
import java.util.concurrent.ThreadLocalRandom;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;
import java.util.concurrent.locks.LockSupport;
import java.util.function.Consumer;

/**
 * Dining philosophers with the naive "left fork, then right fork" order, run on a monitor in
 * {@link LockMonitor.Mode#FAIL_FAST} mode.
 *
 * <p>A barrier makes every philosopher hold their left fork before anyone reaches right, which is
 * the textbook deadlock. Instead of hanging, the philosopher whose wait would close the cycle gets
 * a {@link DeadlockException}, puts the left fork down, backs off briefly and tries again.
 */
public final class PhilosophersDemo {

    /** What happened in one run. */
    public record Result(int mealsEaten, int deadlocksAvoided, String firstRefusal) {
    }

    private static final long MAX_BACKOFF_NANOS = TimeUnit.MILLISECONDS.toNanos(1);

    private final int philosophers;
    private final int mealsEach;
    private final Duration joinTimeout;
    private final Consumer<String> out;

    public PhilosophersDemo(int philosophers, int mealsEach, Duration joinTimeout, Consumer<String> out) {
        if (philosophers < 2) {
            throw new IllegalArgumentException("need at least 2 philosophers");
        }
        if (mealsEach < 1) {
            throw new IllegalArgumentException("mealsEach must be at least 1");
        }
        this.philosophers = philosophers;
        this.mealsEach = mealsEach;
        this.joinTimeout = Objects.requireNonNull(joinTimeout, "joinTimeout");
        this.out = Objects.requireNonNull(out, "out");
    }

    @SuppressWarnings("try") // the Held resources exist only to be closed
    public Result run() throws InterruptedException {
        LockMonitor monitor = new LockMonitor(LockMonitor.Mode.FAIL_FAST);
        List<TrackedLock> forks = new ArrayList<>();
        for (int i = 0; i < philosophers; i++) {
            forks.add(monitor.newLock("fork-" + i));
        }

        AtomicInteger meals = new AtomicInteger();
        AtomicInteger avoided = new AtomicInteger();
        AtomicReference<String> firstRefusal = new AtomicReference<>();
        CyclicBarrier allHoldLeftFork = new CyclicBarrier(philosophers);

        List<Thread> threads = new ArrayList<>();
        for (int i = 0; i < philosophers; i++) {
            TrackedLock left = forks.get(i);
            TrackedLock right = forks.get((i + 1) % philosophers);
            threads.add(Thread.ofPlatform().name("philosopher-" + i).daemon(true).start(() -> {
                Checkpoint checkpoint = () -> awaitBarrier(allHoldLeftFork);
                for (int meal = 0; meal < mealsEach; meal++) {
                    while (true) {
                        try (TrackedLock.Held l = left.acquire()) {
                            checkpoint.reached();
                            try (TrackedLock.Held r = right.acquire()) {
                                meals.incrementAndGet();
                                break;
                            }
                        } catch (DeadlockException e) {
                            avoided.incrementAndGet();
                            if (firstRefusal.compareAndSet(null, Thread.currentThread().getName() + ": " + e.getMessage())) {
                                out.accept("Refused " + firstRefusal.get());
                            }
                            LockSupport.parkNanos(ThreadLocalRandom.current().nextLong(MAX_BACKOFF_NANOS));
                        } catch (InterruptedException e) {
                            Thread.currentThread().interrupt();
                            return;
                        } finally {
                            checkpoint = Checkpoint.NONE; // the barrier only stages the first attempt
                        }
                    }
                }
            }));
        }

        for (Thread thread : threads) {
            if (!thread.join(joinTimeout)) {
                throw new IllegalStateException(thread.getName() + " did not finish within " + joinTimeout);
            }
        }
        out.accept("Done: " + meals.get() + " meals eaten, " + avoided.get() + " deadlock(s) avoided");
        return new Result(meals.get(), avoided.get(), firstRefusal.get());
    }

    private static void awaitBarrier(CyclicBarrier barrier) throws InterruptedException {
        try {
            barrier.await();
        } catch (BrokenBarrierException e) {
            throw new IllegalStateException("another philosopher failed before the table was set", e);
        }
    }
}
