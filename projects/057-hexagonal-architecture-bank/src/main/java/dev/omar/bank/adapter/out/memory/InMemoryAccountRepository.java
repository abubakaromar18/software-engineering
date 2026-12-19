package dev.omar.bank.adapter.out.memory;

import dev.omar.bank.application.port.out.AccountRepository;
import dev.omar.bank.application.port.out.ConcurrentUpdateException;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import java.util.Objects;
import java.util.Optional;

public final class InMemoryAccountRepository implements AccountRepository {

    private final InMemoryStore store;

    public InMemoryAccountRepository(InMemoryStore store) {
        this.store = Objects.requireNonNull(store, "store");
    }

    @Override
    public Optional<Account> findById(AccountId id) {
        return Optional.ofNullable(store.accounts().get(id));
    }

    @Override
    public Account insert(Account account) {
        if (account.version() != 0) {
            throw new IllegalArgumentException("only unsaved (version 0) accounts can be inserted");
        }
        Account saved = account.withVersion(1);
        if (store.accounts().putIfAbsent(account.id(), saved) != null) {
            throw new IllegalStateException("account " + account.id() + " already exists");
        }
        return saved;
    }

    @Override
    public Account update(Account account) {
        Account current = store.accounts().get(account.id());
        if (current == null || current.version() != account.version()) {
            throw new ConcurrentUpdateException("account " + account.id() + " was modified or removed concurrently");
        }
        Account saved = account.withVersion(account.version() + 1);
        store.accounts().put(account.id(), saved);
        return saved;
    }
}
