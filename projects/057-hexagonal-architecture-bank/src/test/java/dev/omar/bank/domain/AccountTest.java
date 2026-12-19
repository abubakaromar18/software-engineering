package dev.omar.bank.domain;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotSame;
import static org.junit.jupiter.api.Assertions.assertThrows;

import org.junit.jupiter.api.Test;

class AccountTest {

    private static final AccountId ID = new AccountId("acc-1");

    @Test
    void newAccountsStartEmptyAtVersionZero() {
        Account account = Account.open(ID, "  Ada  ", Money.ZERO);
        assertEquals(Money.ZERO, account.balance());
        assertEquals("Ada", account.owner());
        assertEquals(0, account.version());
    }

    @Test
    void depositAndWithdrawReturnNewInstances() {
        Account original = Account.open(ID, "Ada", Money.ZERO);
        Account funded = original.deposit(Money.parse("100"));
        Account spent = funded.withdraw(Money.parse("30.25"));

        assertNotSame(original, funded);
        assertEquals(Money.ZERO, original.balance());
        assertEquals(Money.parse("100"), funded.balance());
        assertEquals(Money.parse("69.75"), spent.balance());
    }

    @Test
    void withdrawalMayUseOverdraftButNotExceedIt() {
        Account account = Account.open(ID, "Ada", Money.parse("50")).deposit(Money.parse("10"));
        assertEquals(Money.parse("60"), account.available());

        Account overdrawn = account.withdraw(Money.parse("60"));
        assertEquals(Money.parse("-50"), overdrawn.balance());

        InsufficientFundsException e =
                assertThrows(InsufficientFundsException.class, () -> overdrawn.withdraw(Money.parse("0.01")));
        assertEquals(Money.ZERO, e.available());
        assertEquals(Money.parse("0.01"), e.requested());
    }

    @Test
    void amountsMustBePositive() {
        Account account = Account.open(ID, "Ada", Money.ZERO);
        assertThrows(InvalidAmountException.class, () -> account.deposit(Money.ZERO));
        assertThrows(InvalidAmountException.class, () -> account.withdraw(Money.parse("-1")));
    }

    @Test
    void invariantsAreCheckedOnConstruction() {
        assertThrows(DomainException.class, () -> Account.open(ID, " ", Money.ZERO));
        assertThrows(DomainException.class, () -> Account.open(ID, "x".repeat(201), Money.ZERO));
        assertThrows(InvalidAmountException.class, () -> Account.open(ID, "Ada", Money.parse("-1")));
        assertThrows(DomainException.class, () -> new Account(ID, "Ada", Money.parse("-10"), Money.parse("5"), 1));
        assertThrows(DomainException.class, () -> new AccountId(""));
    }
}
