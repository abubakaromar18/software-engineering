package dev.omar.bank.application.port.out;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import java.util.Optional;

/**
 * Driven port for account persistence. Implementations must be called inside
 * {@link TransactionManager#inTransaction}.
 */
public interface AccountRepository {

    Optional<Account> findById(AccountId id);

    /** Stores a new account (version 0) and returns it at version 1. */
    Account insert(Account account);

    /**
     * Stores a changed account if nobody else has written it since it was read, and returns it
     * with its version bumped.
     *
     * @throws ConcurrentUpdateException if the stored version differs from {@code account.version()}
     */
    Account update(Account account);
}
