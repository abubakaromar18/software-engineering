package dev.omar.deadlock.lock;

import java.time.Duration;
import java.util.Objects;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.locks.ReentrantLock;

/**
 * A reentrant mutual-exclusion lock that tells its {@link LockMonitor} who holds it and who waits for it.
 *
 * <p>It wraps (rather than extends) {@link ReentrantLock}, so every acquisition path goes through
 * the instrumentation. It deliberately does not implement {@link java.util.concurrent.locks.Lock}:
 * {@code newCondition()} would let a thread release the lock inside {@code await()} without the
 * monitor knowing, which would make the recorded ownership wrong.
 *
 * <pre>{@code
 * try (var held = account.lock().acquireInterruptibly()) {
 *     // critical section
 * }
 * }</pre>
 */
public final class TrackedLock {

    private final String name;
    private final LockMonitor monitor;
    private final ReentrantLock delegate;

    TrackedLock(String name, LockMonitor monitor, boolean fair) {
        if (Objects.requireNonNull(name, "name").isBlank()) {
            throw new IllegalArgumentException("lock name must not be blank");
        }
        this.name = name;
        this.monitor = Objects.requireNonNull(monitor, "monitor");
        this.delegate = new ReentrantLock(fair);
    }

    public String name() {
        return name;
    }

    /** Acquires, waiting uninterruptibly. In fail-fast mode, throws {@link DeadlockException} instead of deadlocking. */
    public void lock() {
        if (tryAcquireNow()) {
            return;
        }
        Thread me = Thread.currentThread();
        monitor.beforeWait(me, this, WaitKind.UNINTERRUPTIBLE);
        delegate.lock();
        monitor.acquired(me, this);
    }

    /** Acquires, waiting until the lock is free or the thread is interrupted. */
    public void lockInterruptibly() throws InterruptedException {
        if (Thread.interrupted()) {
            throw new InterruptedException();
        }
        if (tryAcquireNow()) {
            return;
        }
        Thread me = Thread.currentThread();
        monitor.beforeWait(me, this, WaitKind.INTERRUPTIBLE);
        try {
            delegate.lockInterruptibly();
        } catch (InterruptedException e) {
            monitor.waitAbandoned(me);
            throw e;
        }
        monitor.acquired(me, this);
    }

    /** Acquires only if the lock is free right now (or already held by this thread). Never waits. */
    public boolean tryLock() {
        return tryAcquireNow();
    }

    /** Acquires if the lock becomes free within {@code timeout}. */
    public boolean tryLock(Duration timeout) throws InterruptedException {
        Objects.requireNonNull(timeout, "timeout");
        if (Thread.interrupted()) {
            throw new InterruptedException();
        }
        if (tryAcquireNow()) {
            return true;
        }
        if (timeout.isNegative() || timeout.isZero()) {
            return false;
        }
        Thread me = Thread.currentThread();
        monitor.beforeWait(me, this, WaitKind.TIMED);
        boolean acquired;
        try {
            acquired = delegate.tryLock(timeout.toNanos(), TimeUnit.NANOSECONDS);
        } catch (InterruptedException e) {
            monitor.waitAbandoned(me);
            throw e;
        }
        if (acquired) {
            monitor.acquired(me, this);
        } else {
            monitor.waitAbandoned(me);
        }
        return acquired;
    }

    /** Releases one hold. Throws {@link IllegalMonitorStateException} if the caller does not hold the lock. */
    public void unlock() {
        if (!delegate.isHeldByCurrentThread()) {
            throw new IllegalMonitorStateException(name + " is not held by " + Thread.currentThread().getName());
        }
        // Record first, then unlock: the monitor must never show an owner that has already let go.
        monitor.released(Thread.currentThread(), this);
        delegate.unlock();
    }

    /** {@link #lock()} for use with try-with-resources. */
    public Held acquire() {
        lock();
        return new Held(this);
    }

    /** {@link #lockInterruptibly()} for use with try-with-resources. */
    public Held acquireInterruptibly() throws InterruptedException {
        lockInterruptibly();
        return new Held(this);
    }

    public boolean isHeldByCurrentThread() {
        return delegate.isHeldByCurrentThread();
    }

    /** Hold count of the current thread (0 if it does not hold the lock). */
    public int holdCount() {
        return delegate.getHoldCount();
    }

    @Override
    public String toString() {
        return "TrackedLock[" + name + "]";
    }

    private boolean tryAcquireNow() {
        if (delegate.tryLock()) {
            monitor.acquired(Thread.currentThread(), this);
            return true;
        }
        return false;
    }

    /** One hold of a {@link TrackedLock}; closing it unlocks exactly once. */
    public static final class Held implements AutoCloseable {
        private final TrackedLock lock;
        private boolean closed;

        private Held(TrackedLock lock) {
            this.lock = lock;
        }

        @Override
        public void close() {
            if (!closed) {
                closed = true;
                lock.unlock();
            }
        }
    }
}
