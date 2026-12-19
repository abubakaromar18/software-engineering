package dev.omar.bank.domain;

import java.time.Instant;
import java.util.Objects;

/**
 * One immutable line on an account statement. The two legs of a transfer share a
 * {@code reference} so they can be correlated.
 */
public record LedgerEntry(
        String id,
        AccountId accountId,
        EntryType type,
        Money amount,
        Money balanceAfter,
        Instant occurredAt,
        String reference) {

    public enum EntryType {
        DEPOSIT,
        WITHDRAWAL,
        TRANSFER_IN,
        TRANSFER_OUT
    }

    public LedgerEntry {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(accountId, "accountId");
        Objects.requireNonNull(type, "type");
        Objects.requireNonNull(amount, "amount");
        Objects.requireNonNull(balanceAfter, "balanceAfter");
        Objects.requireNonNull(occurredAt, "occurredAt");
        Objects.requireNonNull(reference, "reference");
        if (!amount.isPositive()) {
            throw new InvalidAmountException("ledger amounts are always positive; the type gives the direction");
        }
    }
}
