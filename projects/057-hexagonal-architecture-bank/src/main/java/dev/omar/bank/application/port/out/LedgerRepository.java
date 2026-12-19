package dev.omar.bank.application.port.out;

import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import java.util.List;

/** Driven port for the append-only ledger. */
public interface LedgerRepository {

    void append(LedgerEntry entry);

    /** Entries for one account in the order they were appended. */
    List<LedgerEntry> findByAccount(AccountId accountId);
}
