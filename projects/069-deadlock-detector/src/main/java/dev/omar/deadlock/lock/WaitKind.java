package dev.omar.deadlock.lock;

import java.util.Locale;

/** How a thread is waiting for a lock. This decides whether a deadlock can be broken from outside. */
public enum WaitKind {
    /** {@code lock()}: only releasing the lock ends the wait. Cannot be broken. */
    UNINTERRUPTIBLE,
    /** {@code lockInterruptibly()}: another thread can break the wait with {@link Thread#interrupt()}. */
    INTERRUPTIBLE,
    /** {@code tryLock(timeout)}: the wait ends by itself, and can also be interrupted. */
    TIMED;

    public boolean canBeInterrupted() {
        return this != UNINTERRUPTIBLE;
    }

    public String label() {
        return name().toLowerCase(Locale.ROOT);
    }
}
