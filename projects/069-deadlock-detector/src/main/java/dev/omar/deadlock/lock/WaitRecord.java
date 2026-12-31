package dev.omar.deadlock.lock;

import java.util.Objects;

/**
 * The lock a thread is currently blocked on, and how it is blocked.
 *
 * @param waitId unique per wait episode, so the same threads deadlocking on the same locks a
 *               second time are distinguishable from the first time
 */
public record WaitRecord(TrackedLock lock, WaitKind kind, long waitId) {
    public WaitRecord {
        Objects.requireNonNull(lock, "lock");
        Objects.requireNonNull(kind, "kind");
    }
}
