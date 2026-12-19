package dev.omar.bank.domain;

import java.util.Objects;

/** Opaque account identifier. Comparable so that writers can lock accounts in a stable order. */
public record AccountId(String value) implements Comparable<AccountId> {

    public AccountId {
        Objects.requireNonNull(value, "value");
        if (value.isBlank()) {
            throw new DomainException("account id must not be blank");
        }
    }

    @Override
    public int compareTo(AccountId other) {
        return value.compareTo(other.value);
    }

    @Override
    public String toString() {
        return value;
    }
}
