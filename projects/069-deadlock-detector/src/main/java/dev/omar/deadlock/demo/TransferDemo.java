package dev.omar.deadlock.demo;

import dev.omar.deadlock.detect.DeadlockListener;
import dev.omar.deadlock.detect.InterruptVictimResolver;
import dev.omar.deadlock.detect.Watchdog;
import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;

import java.time.Duration;
import java.util.List;
import java.util.Objects;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/**
 * The classic lock-ordering deadlock: one thread moves money A -> B, another B -> A, and each locks
 * the source account first. A latch makes both threads hold their first lock before either asks
 * for the second, so the first transfer deadlocks on every run.
 *
 * <p>A {@link Watchdog} finds the cycle, prints it, and an {@link InterruptVictimResolver}
 * interrupts one thread. The victim's try-with-resources blocks release its lock, it retries, and
 * both threads finish. Money is conserved throughout.
 */
public final class TransferDemo {

    /** What happened in one run. */
    public record Result(long totalBefore, long totalAfter, int transfersCompleted, int deadlocksDetected, int victimRetries) {
    }

    private static final long OPENING_BALANCE = 1_000;

    private final int transfersPerThread;
    private final Duration scanInterval;
    private final Duration joinTimeout;
    private final Consumer<String> out;

    public TransferDemo(int transfersPerThread, Duration scanInterval, Duration joinTimeout, Consumer<String> out) {
        if (transfersPerThread < 1) {
            throw new IllegalArgumentException("transfersPerThread must be at least 1");
        }
        this.transfersPerThread = transfersPerThread;
        this.scanInterval = Objects.requireNonNull(scanInterval, "scanInterval");
        this.joinTimeout = Objects.requireNonNull(joinTimeout, "joinTimeout");
        this.out = Objects.requireNonNull(out, "out");
    }

    public Result run() throws InterruptedException {
        LockMonitor monitor = new LockMonitor(LockMonitor.Mode.DETECT);
        Account a = new Account("account-A", OPENING_BALANCE, monitor);
        Account b = new Account("account-B", OPENING_BALANCE, monitor);

        AtomicInteger detected = new AtomicInteger();
        AtomicInteger retries = new AtomicInteger();
        AtomicInteger completed = new AtomicInteger();
        DeadlockListener report = deadlock -> {
            detected.incrementAndGet();
            out.accept(deadlock.describe());
        };
        List<DeadlockListener> listeners = List.of(report, new InterruptVictimResolver(out));

        CountDownLatch bothHoldFirstLock = new CountDownLatch(2);
        Checkpoint forceDeadlock = () -> {
            bothHoldFirstLock.countDown();
            bothHoldFirstLock.await();
        };

        try (Watchdog watchdog = new Watchdog(monitor, scanInterval, listeners,
                error -> out.accept("watchdog listener failed: " + error))) {
            watchdog.start();
            Thread t1 = worker("transfer-1", a, b, forceDeadlock, completed, retries);
            Thread t2 = worker("transfer-2", b, a, forceDeadlock, completed, retries);
            joinOrFail(t1);
            joinOrFail(t2);
        }

        long total = totalOf(a, b);
        out.accept("Done: " + completed.get() + " transfers, " + detected.get() + " deadlock(s) detected, "
                + retries.get() + " victim retr" + (retries.get() == 1 ? "y" : "ies") + ", total balance " + total);
        return new Result(2 * OPENING_BALANCE, total, completed.get(), detected.get(), retries.get());
    }

    private Thread worker(String name, Account from, Account to, Checkpoint firstTime,
                          AtomicInteger completed, AtomicInteger retries) {
        return Thread.ofPlatform().name(name).daemon(true).start(() -> {
            Checkpoint checkpoint = firstTime;
            for (int i = 0; i < transfersPerThread; i++) {
                long amount = 1 + i % 5;
                while (true) {
                    try {
                        transfer(from, to, amount, checkpoint);
                        completed.incrementAndGet();
                        break;
                    } catch (InterruptedException e) {
                        // Chosen as the victim: our locks were released on the way out; try again.
                        retries.incrementAndGet();
                    } finally {
                        checkpoint = Checkpoint.NONE; // force the deadlock only once
                    }
                }
            }
        });
    }

    /** Deliberately locks in argument order (source first): the bug this demo exists to catch. */
    @SuppressWarnings("try") // the Held resources exist only to be closed
    private static void transfer(Account from, Account to, long amount, Checkpoint afterFirstLock)
            throws InterruptedException {
        try (TrackedLock.Held source = from.lock().acquireInterruptibly()) {
            afterFirstLock.reached();
            try (TrackedLock.Held target = to.lock().acquireInterruptibly()) {
                from.withdraw(amount);
                to.deposit(amount);
            }
        }
    }

    private void joinOrFail(Thread thread) throws InterruptedException {
        if (!thread.join(joinTimeout)) {
            throw new IllegalStateException(thread.getName() + " did not finish within " + joinTimeout);
        }
    }

    @SuppressWarnings("try")
    private static long totalOf(Account a, Account b) {
        try (TrackedLock.Held first = a.lock().acquire(); TrackedLock.Held second = b.lock().acquire()) {
            return a.balance() + b.balance();
        }
    }
}
