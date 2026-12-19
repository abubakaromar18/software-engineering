package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.AccountId;

/** The requested account does not exist. */
public final class AccountNotFoundException extends RuntimeException {

    private static final long serialVersionUID = 1L;

    public AccountNotFoundException(AccountId id) {
        super("account " + id + " not found");
    }
}
