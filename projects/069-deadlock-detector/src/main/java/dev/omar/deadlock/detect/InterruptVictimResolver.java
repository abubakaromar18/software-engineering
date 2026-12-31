package dev.omar.deadlock.detect;

import java.util.Comparator;
import java.util.Objects;
import java.util.Optional;
import java.util.function.Consumer;

/**
 * Breaks a deadlock by interrupting one victim, the way a database aborts one transaction.
 *
 * <p>Only threads waiting interruptibly (or with a timeout) can be victims. Among those it picks the
 * one holding the fewest locks, since it has the least work to undo, and breaks ties by the
 * highest thread id (the youngest thread). A cycle made only of {@code lock()} waits cannot be
 * broken from outside; the resolver reports it and leaves it alone.
 *
 * <p>The victim's {@code lockInterruptibly()} throws {@link InterruptedException}; the code around
 * it is expected to release its locks (try-with-resources) and retry.
 */
public final class InterruptVictimResolver implements DeadlockListener {

    private static final Comparator<Deadlock.Participant> CHEAPEST_VICTIM =
            Comparator.<Deadlock.Participant>comparingInt(p -> p.heldLocks().size())
                    .thenComparing(p -> p.thread().threadId(), Comparator.reverseOrder());

    private final Consumer<String> log;

    public InterruptVictimResolver(Consumer<String> log) {
        this.log = Objects.requireNonNull(log, "log");
    }

    /** The thread to interrupt, or empty if no participant can be interrupted. */
    public Optional<Thread> selectVictim(Deadlock deadlock) {
        return deadlock.participants().stream()
                .filter(p -> p.waitingFor().kind().canBeInterrupted())
                .min(CHEAPEST_VICTIM)
                .map(Deadlock.Participant::thread);
    }

    @Override
    public void onDeadlock(Deadlock deadlock) {
        selectVictim(deadlock).ifPresentOrElse(
                victim -> {
                    log.accept("Resolving: interrupting \"" + victim.getName() + "\"");
                    victim.interrupt();
                },
                () -> log.accept("Cannot resolve: every thread in the cycle waits uninterruptibly"));
    }
}
