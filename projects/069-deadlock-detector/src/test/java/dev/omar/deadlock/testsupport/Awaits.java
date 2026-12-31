package dev.omar.deadlock.testsupport;

import java.time.Duration;
import java.util.function.BooleanSupplier;

/** Polling waits for conditions set by other threads, with a hard timeout so a broken test fails instead of hanging. */
public final class Awaits {

    public static final Duration DEFAULT_TIMEOUT = Duration.ofSeconds(10);

    private Awaits() {
    }

    public static void until(String what, BooleanSupplier condition) {
        until(what, condition, DEFAULT_TIMEOUT);
    }

    public static void until(String what, BooleanSupplier condition, Duration timeout) {
        long deadline = System.nanoTime() + timeout.toNanos();
        while (!condition.getAsBoolean()) {
            if (System.nanoTime() > deadline) {
                throw new AssertionError("timed out after " + timeout + " waiting for: " + what);
            }
            try {
                Thread.sleep(2);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                throw new AssertionError("interrupted while waiting for: " + what, e);
            }
        }
    }

    /** True once the thread is parked (blocked in a lock), not merely about to be. */
    public static boolean isParked(Thread thread) {
        Thread.State state = thread.getState();
        return state == Thread.State.WAITING || state == Thread.State.TIMED_WAITING;
    }
}
