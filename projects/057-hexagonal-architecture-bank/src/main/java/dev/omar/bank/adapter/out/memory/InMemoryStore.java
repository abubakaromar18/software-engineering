package dev.omar.bank.adapter.out.memory;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.locks.ReentrantLock;

/**
 * Shared state behind the in-memory repositories. One lock serialises all transactions, which is
 * the simplest correct isolation level (SERIALIZABLE by construction) at the cost of throughput.
 *
 * <p>Because {@link Account} and {@link LedgerEntry} are immutable, a shallow copy of the
 * collections is a complete snapshot, which is how rollback works.
 */
public final class InMemoryStore {

    private final ReentrantLock lock = new ReentrantLock();
    private Map<AccountId, Account> accounts = new HashMap<>();
    private List<LedgerEntry> ledger = new ArrayList<>();

    record Snapshot(Map<AccountId, Account> accounts, List<LedgerEntry> ledger) {}

    ReentrantLock lock() {
        return lock;
    }

    Map<AccountId, Account> accounts() {
        requireTransaction();
        return accounts;
    }

    List<LedgerEntry> ledger() {
        requireTransaction();
        return ledger;
    }

    Snapshot snapshot() {
        return new Snapshot(new HashMap<>(accounts), new ArrayList<>(ledger));
    }

    void restore(Snapshot snapshot) {
        accounts = snapshot.accounts();
        ledger = snapshot.ledger();
    }

    private void requireTransaction() {
        if (!lock.isHeldByCurrentThread()) {
            throw new IllegalStateException("in-memory repositories must be used inside a transaction");
        }
    }
}
