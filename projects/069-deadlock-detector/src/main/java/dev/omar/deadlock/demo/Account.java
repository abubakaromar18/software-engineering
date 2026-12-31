package dev.omar.deadlock.demo;

import dev.omar.deadlock.lock.LockMonitor;
import dev.omar.deadlock.lock.TrackedLock;

/** A bank account whose balance is guarded by its own tracked lock. */
final class Account {

    private final TrackedLock lock;
    private long balance; // guarded by lock

    Account(String name, long openingBalance, LockMonitor monitor) {
        this.lock = monitor.newLock(name);
        this.balance = openingBalance;
    }

    TrackedLock lock() {
        return lock;
    }

    String name() {
        return lock.name();
    }

    long balance() {
        requireHeld();
        return balance;
    }

    void withdraw(long amount) {
        requireHeld();
        if (amount > balance) {
            throw new IllegalStateException(name() + " has insufficient funds for " + amount);
        }
        balance -= amount;
    }

    void deposit(long amount) {
        requireHeld();
        balance += amount;
    }

    private void requireHeld() {
        if (!lock.isHeldByCurrentThread()) {
            throw new IllegalStateException(name() + " accessed without holding its lock");
        }
    }
}
