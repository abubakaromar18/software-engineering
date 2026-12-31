package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.testsupport.Awaits;
import dev.omar.deadlock.testsupport.StagedDeadlock;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

@SuppressWarnings("try") // staged deadlocks are resources that exist only to be closed
class WatchdogTest {

    private static final Duration SLOW = Duration.ofHours(1); // for tests that call scanOnce() themselves

    private final LockMonitor monitor = new LockMonitor();
    private final List<Deadlock> seen = new CopyOnWriteArrayList<>();
    private final List<Throwable> errors = new CopyOnWriteArrayList<>();

    @Test
    void reportsEachDeadlockOnceAcrossScans() throws InterruptedException {
        try (Watchdog watchdog = new Watchdog(monitor, SLOW, List.of(seen::add), errors::add);
             StagedDeadlock staged = StagedDeadlock.ring(monitor, "dup", 2)) {
            assertEquals(1, watchdog.scanOnce().size());
            assertEquals(0, watchdog.scanOnce().size());
            assertEquals(0, watchdog.scanOnce().size());
            assertEquals(1, seen.size());
            assertEquals(staged.threads(), seen.get(0).threads());
        }
    }

    @Test
    void aFreshDeadlockOnTheSameLocksIsReportedAgain() throws InterruptedException {
        try (Watchdog watchdog = new Watchdog(monitor, SLOW, List.of(seen::add), errors::add)) {
            try (StagedDeadlock first = StagedDeadlock.ring(monitor, "again", 2)) {
                watchdog.scanOnce();
            }
            try (StagedDeadlock second = StagedDeadlock.ring(monitor, "again", 2)) {
                watchdog.scanOnce();
            }
        }
        assertEquals(2, seen.size());
    }

    @Test
    void failingListenerDoesNotStopTheOthers() throws InterruptedException {
        DeadlockListener broken = d -> {
            throw new IllegalStateException("listener bug");
        };
        try (Watchdog watchdog = new Watchdog(monitor, SLOW, List.of(broken, seen::add), errors::add);
             StagedDeadlock staged = StagedDeadlock.ring(monitor, "err", 2)) {
            watchdog.scanOnce();
        }
        assertEquals(1, seen.size());
        assertEquals(1, errors.size());
        assertEquals("listener bug", errors.get(0).getMessage());
    }

    @Test
    void scheduledScanningFindsDeadlockByItself() throws InterruptedException {
        try (Watchdog watchdog = new Watchdog(monitor, Duration.ofMillis(10), List.of(seen::add), errors::add).start();
             StagedDeadlock staged = StagedDeadlock.ring(monitor, "bg", 2)) {
            Awaits.until("watchdog reports", () -> !seen.isEmpty());
            assertThrows(IllegalStateException.class, watchdog::start);
        }
        assertTrue(errors.isEmpty());
    }

    @Test
    void rejectsNonPositiveInterval() {
        assertThrows(IllegalArgumentException.class,
                () -> new Watchdog(monitor, Duration.ZERO, List.of(), errors::add));
        assertThrows(IllegalArgumentException.class,
                () -> new Watchdog(monitor, Duration.ofMillis(-1), List.of(), errors::add));
    }
}
