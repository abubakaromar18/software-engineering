package dev.omar.deadlock.detect;

import dev.omar.deadlock.lock.LockMonitor;

import java.time.Duration;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import java.util.Set;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

/**
 * Periodically scans a {@link LockMonitor} and tells its listeners about each <em>new</em> deadlock.
 *
 * <p>Detection after the fact (rather than prevention) is cheap on the hot path: lock and unlock
 * only update the monitor, and the graph work happens on this background thread. The price is
 * latency: a deadlock is noticed up to one interval after it forms.
 *
 * <p>A deadlock is reported once, however many scans see it. Once it disappears (resolved), the
 * same cycle forming again counts as new. A listener that throws does not stop the others or the
 * scanning; the error goes to the error handler.
 */
public final class Watchdog implements AutoCloseable {

    private final LockMonitor monitor;
    private final Duration interval;
    private final List<DeadlockListener> listeners;
    private final Consumer<Throwable> errorHandler;
    private final DeadlockDetector detector = new DeadlockDetector();
    private final Set<Set<Long>> reported = new HashSet<>();
    private ScheduledExecutorService scheduler;

    public Watchdog(LockMonitor monitor, Duration interval, List<DeadlockListener> listeners,
                    Consumer<Throwable> errorHandler) {
        this.monitor = Objects.requireNonNull(monitor, "monitor");
        this.interval = Objects.requireNonNull(interval, "interval");
        if (interval.isNegative() || interval.isZero()) {
            throw new IllegalArgumentException("interval must be positive: " + interval);
        }
        this.listeners = List.copyOf(listeners);
        this.errorHandler = Objects.requireNonNull(errorHandler, "errorHandler");
    }

    /** Starts scanning on a daemon thread named {@code deadlock-watchdog}. */
    public synchronized Watchdog start() {
        if (scheduler != null) {
            throw new IllegalStateException("watchdog already started");
        }
        scheduler = Executors.newSingleThreadScheduledExecutor(task -> {
            Thread thread = new Thread(task, "deadlock-watchdog");
            thread.setDaemon(true); // never keep the JVM alive just to watch
            return thread;
        });
        long nanos = interval.toNanos();
        scheduler.scheduleWithFixedDelay(this::scanSafely, nanos, nanos, TimeUnit.NANOSECONDS);
        return this;
    }

    /**
     * Runs one scan now and notifies listeners of new deadlocks.
     *
     * @return the deadlocks that were new in this scan
     */
    public synchronized List<Deadlock> scanOnce() {
        List<Deadlock> current = detector.detect(monitor);
        Set<Set<Long>> currentKeys = new HashSet<>();
        List<Deadlock> fresh = new ArrayList<>();
        for (Deadlock deadlock : current) {
            currentKeys.add(deadlock.key());
            if (!reported.contains(deadlock.key())) {
                fresh.add(deadlock);
            }
        }
        reported.retainAll(currentKeys);
        reported.addAll(currentKeys);
        for (Deadlock deadlock : fresh) {
            notifyListeners(deadlock);
        }
        return fresh;
    }

    @Override
    public synchronized void close() {
        if (scheduler != null) {
            scheduler.shutdownNow();
            scheduler = null;
        }
    }

    private void notifyListeners(Deadlock deadlock) {
        for (DeadlockListener listener : listeners) {
            try {
                listener.onDeadlock(deadlock);
            } catch (RuntimeException e) {
                errorHandler.accept(e);
            }
        }
    }

    /** An exception escaping a scheduled task would silently cancel all future runs. */
    private void scanSafely() {
        try {
            scanOnce();
        } catch (RuntimeException e) {
            errorHandler.accept(e);
        }
    }
}
