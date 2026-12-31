package dev.omar.deadlock.lock;

import java.io.Serial;
import java.util.List;
import java.util.stream.Collectors;

/**
 * Thrown in {@link LockMonitor.Mode#FAIL_FAST} mode instead of blocking, when the calling thread's
 * wait would complete a cycle. The caller did not get the lock; it should release what it holds
 * (try-with-resources does that) and retry or give up.
 */
public final class DeadlockException extends RuntimeException {

    @Serial
    private static final long serialVersionUID = 1L;

    /** Transient: threads and locks are not serializable, and only matter inside this JVM. */
    private final transient List<WaitEdge> cycle;

    public DeadlockException(List<WaitEdge> cycle) {
        super("waiting would deadlock: " + cycle.stream().map(WaitEdge::describe).collect(Collectors.joining(", ")));
        this.cycle = List.copyOf(cycle);
    }

    /** The cycle, starting with the calling thread's own (refused) wait. */
    public List<WaitEdge> cycle() {
        return cycle;
    }
}
