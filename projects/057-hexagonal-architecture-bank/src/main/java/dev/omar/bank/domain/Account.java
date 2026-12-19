package dev.omar.bank.domain;

import java.util.Objects;

/**
 * The account aggregate. Immutable: every operation returns a new {@code Account}, which keeps
 * rollback trivial for the in-memory adapter and makes illegal intermediate states unrepresentable.
 *
 * <p>{@code version} is owned by persistence (optimistic concurrency); the domain carries it but
 * never changes it.
 */
public record Account(AccountId id, String owner, Money balance, Money overdraftLimit, long version) {

    public static final int MAX_OWNER_LENGTH = 200;

    public Account {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(owner, "owner");
        Objects.requireNonNull(balance, "balance");
        Objects.requireNonNull(overdraftLimit, "overdraftLimit");
        owner = owner.strip();
        if (owner.isEmpty()) {
            throw new DomainException("owner must not be blank");
        }
        if (owner.length() > MAX_OWNER_LENGTH) {
            throw new DomainException("owner must be at most " + MAX_OWNER_LENGTH + " characters");
        }
        if (overdraftLimit.isNegative()) {
            throw new InvalidAmountException("overdraft limit must not be negative");
        }
        if (balance.isLessThan(overdraftLimit.negate())) {
            throw new DomainException("balance " + balance + " exceeds overdraft limit " + overdraftLimit);
        }
        if (version < 0) {
            throw new IllegalArgumentException("version must not be negative");
        }
    }

    /** A brand-new, empty account that has never been persisted. */
    public static Account open(AccountId id, String owner, Money overdraftLimit) {
        return new Account(id, owner, Money.ZERO, overdraftLimit, 0);
    }

    public Account deposit(Money amount) {
        requirePositive(amount, "deposit");
        return withBalance(balance.plus(amount));
    }

    public Account withdraw(Money amount) {
        requirePositive(amount, "withdrawal");
        if (available().isLessThan(amount)) {
            throw new InsufficientFundsException(id, amount, available());
        }
        return withBalance(balance.minus(amount));
    }

    /** How much can still be withdrawn, counting the overdraft facility. */
    public Money available() {
        return balance.plus(overdraftLimit);
    }

    /** Used by repositories after a successful write. */
    public Account withVersion(long newVersion) {
        return new Account(id, owner, balance, overdraftLimit, newVersion);
    }

    private Account withBalance(Money newBalance) {
        return new Account(id, owner, newBalance, overdraftLimit, version);
    }

    private static void requirePositive(Money amount, String what) {
        Objects.requireNonNull(amount, "amount");
        if (!amount.isPositive()) {
            throw new InvalidAmountException(what + " amount must be positive, was " + amount);
        }
    }
}
