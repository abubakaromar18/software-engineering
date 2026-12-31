package dev.omar.deadlock.lock;

import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;

/**
 * The bookkeeping behind a family of {@link TrackedLock}s: current owners (with hold counts, for
 * reentrancy) and current waiters.
 *
 * <p><b>Design choice:</b> all state sits behind one intrinsic lock. Every lock and unlock pays a
 * short, uncontended-in-the-common-case critical section, and in exchange a {@link #snapshot()} is
 * always <em>consistent</em>: it can never show an ownership that has already ended next to a
 * wait that has not begun. That rules out false positives without any confirm-twice heuristics.
 *
 * <p><b>Ordering rules that keep snapshots honest</b> (see {@link TrackedLock}):
 * a wait is recorded <em>before</em> the thread blocks, ownership is recorded <em>after</em> it
 * acquires, and a release is recorded <em>before</em> it unlocks. So a recorded owner always really
 * owns the lock, and a recorded waiter is blocked or about to block. A cycle in a snapshot is
 * therefore a real deadlock; at worst a deadlock is seen one scan late.
 */
public final class LockMonitor {

    /** What happens when a thread starts a wait that would complete a cycle. */
    public enum Mode {
        /** Let it block; a {@code Watchdog} or a manual scan finds and reports the deadlock. */
        DETECT,
        /** Refuse the wait by throwing {@link DeadlockException}: deadlock avoidance at acquire time. */
        FAIL_FAST
    }

    private record Hold(Thread owner, int count) {
    }

    private final Mode mode;
    private final Map<TrackedLock, Hold> holds = new HashMap<>();
    private final Map<Thread, WaitRecord> waits = new HashMap<>();
    private long nextWaitId; // guarded by this

    public LockMonitor() {
        this(Mode.DETECT);
    }

    public LockMonitor(Mode mode) {
        this.mode = Objects.requireNonNull(mode, "mode");
    }

    public Mode mode() {
        return mode;
    }

    /** Creates a non-fair tracked lock reporting to this monitor. */
    public TrackedLock newLock(String name) {
        return new TrackedLock(name, this, false);
    }

    /** Creates a fair (FIFO) tracked lock reporting to this monitor. */
    public TrackedLock newFairLock(String name) {
        return new TrackedLock(name, this, true);
    }

    /** A consistent copy of the current state. */
    public synchronized Snapshot snapshot() {
        Map<TrackedLock, Thread> owners = new HashMap<>();
        holds.forEach((lock, hold) -> owners.put(lock, hold.owner()));
        return new Snapshot(owners, waits);
    }

    synchronized void beforeWait(Thread thread, TrackedLock lock, WaitKind kind) {
        if (mode == Mode.FAIL_FAST) {
            Optional<List<WaitEdge>> cycle = WaitChains.cycleClosedBy(thread, lock, kind, this::ownerOf, waits::get);
            if (cycle.isPresent()) {
                throw new DeadlockException(cycle.get());
            }
        }
        waits.put(thread, new WaitRecord(lock, kind, ++nextWaitId));
    }

    synchronized void waitAbandoned(Thread thread) {
        waits.remove(thread);
    }

    synchronized void acquired(Thread thread, TrackedLock lock) {
        waits.remove(thread);
        holds.merge(lock, new Hold(thread, 1), (old, one) -> new Hold(old.owner(), old.count() + 1));
    }

    synchronized void released(Thread thread, TrackedLock lock) {
        Hold hold = holds.get(lock);
        if (hold == null || hold.owner() != thread) {
            // TrackedLock checks ownership first, so reaching this means the bookkeeping is broken.
            throw new IllegalStateException("monitor has no hold of " + lock.name() + " by " + thread.getName());
        }
        if (hold.count() == 1) {
            holds.remove(lock);
        } else {
            holds.put(lock, new Hold(thread, hold.count() - 1));
        }
    }

    private Thread ownerOf(TrackedLock lock) {
        Hold hold = holds.get(lock);
        return hold == null ? null : hold.owner();
    }
}
