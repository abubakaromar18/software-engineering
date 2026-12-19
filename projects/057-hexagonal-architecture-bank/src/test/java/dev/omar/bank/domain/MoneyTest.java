package dev.omar.bank.domain;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.math.BigDecimal;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

class MoneyTest {

    @Test
    void normalisesToTwoDecimalPlaces() {
        assertEquals("10.00", Money.parse("10").toString());
        assertEquals("10.50", Money.parse(" 10.5 ").toString());
        assertEquals(Money.parse("10.50"), Money.parse("10.500"));
    }

    @Test
    void arithmeticIsExact() {
        Money sum = Money.parse("0.10").plus(Money.parse("0.20"));
        assertEquals(Money.parse("0.30"), sum);
        assertEquals(Money.parse("-0.10"), Money.parse("0.10").minus(Money.parse("0.20")));
        assertEquals(Money.ofCents(-250), Money.parse("2.50").negate());
    }

    @ParameterizedTest
    @ValueSource(strings = {"1.005", "abc", "", "1e-3"})
    void rejectsMalformedOrFractionalCentAmounts(String text) {
        assertThrows(InvalidAmountException.class, () -> Money.parse(text));
    }

    @Test
    void comparesByValueNotScale() {
        assertTrue(Money.parse("1.99").isLessThan(Money.parse("2")));
        assertEquals(0, new Money(new BigDecimal("2.0")).compareTo(Money.parse("2.00")));
        assertTrue(Money.ofCents(1).isPositive());
        assertTrue(Money.ofCents(-1).isNegative());
    }
}
