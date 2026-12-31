package dev.omar.deadlock.lock;

import java.util.Objects;

/** One edge of the wait-for graph, with the lock that explains it: {@code waiter} wants {@code lock}, which {@code owner} holds. */
public record WaitEdge(Thread waiter, TrackedLock lock, WaitKind kind, Thread owner) {
    public WaitEdge {
        Objects.requireNonNull(waiter, "waiter");
        Objects.requireNonNull(lock, "lock");
        Objects.requireNonNull(kind, "kind");
        Objects.requireNonNull(owner, "owner");
    }

    /** e.g. {@code "t1" -[account-B, interruptible]-> "t2"}. */
    public String describe() {
        return "\"" + waiter.getName() + "\" -[" + lock.name() + ", " + kind.label() + "]-> \"" + owner.getName() + "\"";
    }
}
