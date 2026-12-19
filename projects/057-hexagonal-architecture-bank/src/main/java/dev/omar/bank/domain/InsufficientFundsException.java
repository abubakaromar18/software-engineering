package dev.omar.bank.domain;

/** A withdrawal would take the balance below the account's overdraft limit. */
public final class InsufficientFundsException extends DomainException {

    private static final long serialVersionUID = 1L;

    private final transient AccountId accountId;
    private final transient Money requested;
    private final transient Money available;

    public InsufficientFundsException(AccountId accountId, Money requested, Money available) {
        super("account " + accountId + " cannot withdraw " + requested + "; available " + available);
        this.accountId = accountId;
        this.requested = requested;
        this.available = available;
    }

    public AccountId accountId() {
        return accountId;
    }

    public Money requested() {
        return requested;
    }

    public Money available() {
        return available;
    }
}
