package dev.omar.bank.adapter.out.memory;

import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import java.util.List;
import java.util.Objects;

public final class InMemoryLedgerRepository implements LedgerRepository {

    private final InMemoryStore store;

    public InMemoryLedgerRepository(InMemoryStore store) {
        this.store = Objects.requireNonNull(store, "store");
    }

    @Override
    public void append(LedgerEntry entry) {
        store.ledger().add(Objects.requireNonNull(entry, "entry"));
    }

    @Override
    public List<LedgerEntry> findByAccount(AccountId accountId) {
        return store.ledger().stream().filter(e -> e.accountId().equals(accountId)).toList();
    }
}
