package dev.omar.deadlock.detect;

/** Called by a {@link Watchdog} once for each newly found deadlock. */
@FunctionalInterface
public interface DeadlockListener {
    void onDeadlock(Deadlock deadlock);
}
