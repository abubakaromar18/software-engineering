package dev.omar.bank.domain;

import java.math.BigDecimal;
import java.util.Objects;

/**
 * A non-fractional-cent amount of money in the bank's single currency.
 *
 * <p>Amounts are always held at scale 2. Values with more than two decimal places are
 * rejected rather than rounded: silently rounding someone's money is a bug, not a feature.
 */
public record Money(BigDecimal amount) implements Comparable<Money> {

    public static final Money ZERO = new Money(BigDecimal.ZERO);

    public Money {
        Objects.requireNonNull(amount, "amount");
        if (amount.stripTrailingZeros().scale() > 2) {
            throw new InvalidAmountException("amount has more than two decimal places: " + amount.toPlainString());
        }
        amount = amount.setScale(2);
    }

    /** Parses a decimal string such as {@code "12.50"}. */
    public static Money parse(String text) {
        Objects.requireNonNull(text, "text");
        try {
            return new Money(new BigDecimal(text.trim()));
        } catch (NumberFormatException e) {
            throw new InvalidAmountException("not a valid amount: '" + text + "'");
        }
    }

    public static Money ofCents(long cents) {
        return new Money(BigDecimal.valueOf(cents, 2));
    }

    public Money plus(Money other) {
        return new Money(amount.add(other.amount));
    }

    public Money minus(Money other) {
        return new Money(amount.subtract(other.amount));
    }

    public Money negate() {
        return new Money(amount.negate());
    }

    public boolean isPositive() {
        return amount.signum() > 0;
    }

    public boolean isNegative() {
        return amount.signum() < 0;
    }

    public boolean isLessThan(Money other) {
        return compareTo(other) < 0;
    }

    @Override
    public int compareTo(Money other) {
        return amount.compareTo(other.amount);
    }

    @Override
    public String toString() {
        return amount.toPlainString();
    }
}
