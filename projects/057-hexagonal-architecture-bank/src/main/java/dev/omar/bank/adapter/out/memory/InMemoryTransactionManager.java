package dev.omar.bank.adapter.out.memory;

import dev.omar.bank.application.port.out.TransactionManager;
import java.util.Objects;
import java.util.concurrent.locks.ReentrantLock;
import java.util.function.Supplier;

/** Lock + snapshot unit of work: take the global lock, remember the state, restore it on failure. */
public final class InMemoryTransactionManager implements TransactionManager {

    private final InMemoryStore store;

    public InMemoryTransactionManager(InMemoryStore store) {
        this.store = Objects.requireNonNull(store, "store");
    }

    @Override
    public <T> T inTransaction(Supplier<T> work) {
        ReentrantLock lock = store.lock();
        lock.lock();
        try {
            if (lock.getHoldCount() > 1) {
                return work.get(); // nested call joins the outer transaction
            }
            InMemoryStore.Snapshot before = store.snapshot();
            try {
                return work.get();
            } catch (RuntimeException | Error e) {
                store.restore(before);
                throw e;
            }
        } finally {
            lock.unlock();
        }
    }
}
