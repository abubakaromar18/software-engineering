package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.WaitEdge;
import dev.omar.deadlock.lock.WaitKind;

import java.util.List;
import java.util.Set;
import java.util.stream.Collectors;

/**
 * One deadlock: a cycle of threads, each holding locks and waiting for a lock the next one holds.
 *
 * @param participants in cycle order, starting with the thread that has the lowest id
 */
public record Deadlock(List<Participant> participants) {

    /** A thread in the cycle, what it holds, the edge to the next thread, and the id of that wait episode. */
    public record Participant(Thread thread, List<String> heldLocks, WaitEdge waitingFor, long waitId) {
        public Participant {
            heldLocks = List.copyOf(heldLocks);
        }
    }

    public Deadlock {
        if (participants.isEmpty()) {
            throw new IllegalArgumentException("a deadlock needs at least one participant");
        }
        participants = List.copyOf(participants);
    }

    public List<Thread> threads() {
        return participants.stream().map(Participant::thread).toList();
    }

    /**
     * Identity for de-duplication across scans. It is built from wait ids, not from edges: if the
     * same two threads deadlock on the same two locks again right after a resolution, before the
     * next scan, the edges are identical but it is a new deadlock and must be reported again.
     */
    public Set<Long> key() {
        return participants.stream().map(Participant::waitId).collect(Collectors.toUnmodifiableSet());
    }

    /** True if at least one wait in the cycle will time out by itself, so the cycle is temporary. */
    public boolean resolvesByTimeout() {
        return participants.stream().anyMatch(p -> p.waitingFor().kind() == WaitKind.TIMED);
    }

    /** A thread-dump style, human-readable report. */
    public String describe() {
        StringBuilder out = new StringBuilder()
                .append("Deadlock detected (").append(participants.size())
                .append(participants.size() == 1 ? " thread" : " threads").append("):");
        for (Participant p : participants) {
            WaitEdge edge = p.waitingFor();
            out.append(System.lineSeparator())
                    .append("  \"").append(p.thread().getName()).append("\" (id ").append(p.thread().threadId()).append(')')
                    .append(" holds ").append(p.heldLocks())
                    .append(" and waits for ").append(edge.lock().name())
                    .append(" (").append(edge.kind().label()).append(')')
                    .append(", held by \"").append(edge.owner().getName()).append('"');
        }
        return out.toString();
    }
}
