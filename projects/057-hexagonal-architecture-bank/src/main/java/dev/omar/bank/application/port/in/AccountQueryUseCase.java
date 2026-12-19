package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import java.util.List;

/** Driving port: read-only views of accounts. */
public interface AccountQueryUseCase {

    Account account(AccountId accountId);

    /** Ledger entries for the account, oldest first. */
    List<LedgerEntry> statement(AccountId accountId);
}
