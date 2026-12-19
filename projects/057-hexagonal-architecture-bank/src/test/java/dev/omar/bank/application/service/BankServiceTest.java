package dev.omar.bank.application.service;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.bank.application.port.in.AccountNotFoundException;
import dev.omar.bank.application.port.in.ConflictException;
import dev.omar.bank.application.port.in.OpenAccountUseCase.OpenAccountCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferReceipt;
import dev.omar.bank.application.port.out.AccountRepository;
import dev.omar.bank.application.port.out.ConcurrentUpdateException;
import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.application.port.out.TransactionManager;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.DomainException;
import dev.omar.bank.domain.InsufficientFundsException;
import dev.omar.bank.domain.InvalidAmountException;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.LedgerEntry.EntryType;
import dev.omar.bank.domain.Money;
import dev.omar.bank.support.TestSupport;
import dev.omar.bank.support.TestSupport.SequentialIds;
import java.time.Duration;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.function.Supplier;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

/**
 * Unit tests for the core with hand-written fakes for every driven port. No adapter code is on
 * the test's path, which is the payoff of the hexagon: the business flow is testable on its own.
 */
class BankServiceTest {

    /** Map-backed repository whose update can be made to fail a set number of times. */
    static final class FakeAccounts implements AccountRepository {
        final Map<AccountId, Account> rows = new HashMap<>();
        final List<AccountId> updateOrder = new ArrayList<>();
        int conflictsToThrow;

        @Override
        public Optional<Account> findById(AccountId id) {
            return Optional.ofNullable(rows.get(id));
        }

        @Override
        public Account insert(Account account) {
            Account saved = account.withVersion(1);
            rows.put(account.id(), saved);
            return saved;
        }

        @Override
        public Account update(Account account) {
            if (conflictsToThrow > 0) {
                conflictsToThrow--;
                throw new ConcurrentUpdateException("simulated conflict");
            }
            updateOrder.add(account.id());
            Account saved = account.withVersion(account.version() + 1);
            rows.put(account.id(), saved);
            return saved;
        }
    }

    static final class FakeLedger implements LedgerRepository {
        final List<LedgerEntry> entries = new ArrayList<>();

        @Override
        public void append(LedgerEntry entry) {
            entries.add(entry);
        }

        @Override
        public List<LedgerEntry> findByAccount(AccountId accountId) {
            return entries.stream().filter(e -> e.accountId().equals(accountId)).toList();
        }
    }

    /** Counts units of work; no real atomicity needed for these tests. */
    static final class CountingTx implements TransactionManager {
        int started;

        @Override
        public <T> T inTransaction(Supplier<T> work) {
            started++;
            return work.get();
        }
    }

    private static final RetryPolicy FAST_RETRIES = new RetryPolicy(4, Duration.ZERO, Duration.ZERO);

    private FakeAccounts accounts;
    private FakeLedger ledger;
    private CountingTx tx;
    private BankService bank;

    @BeforeEach
    void setUp() {
        accounts = new FakeAccounts();
        ledger = new FakeLedger();
        tx = new CountingTx();
        bank = new BankService(accounts, ledger, tx, new SequentialIds(), TestSupport.fixedClock(), FAST_RETRIES);
    }

    private Account open(String owner, String initial) {
        return bank.open(new OpenAccountCommand(owner, Money.parse(initial), Money.ZERO));
    }

    @Test
    void openingWithInitialDepositRecordsALedgerEntry() {
        Account account = open("Ada", "25.00");

        assertEquals(Money.parse("25"), account.balance());
        assertEquals(1, account.version());
        LedgerEntry entry = ledger.entries.getFirst();
        assertEquals(EntryType.DEPOSIT, entry.type());
        assertEquals(TestSupport.NOW, entry.occurredAt());
        assertEquals("initial-deposit", entry.reference());
    }

    @Test
    void openingEmptyAccountRecordsNothing() {
        open("Ada", "0");
        assertTrue(ledger.entries.isEmpty());
        assertThrows(InvalidAmountException.class, () -> open("Ada", "-1"));
    }

    @Test
    void depositAndWithdrawUpdateBalanceAndLedger() {
        AccountId id = open("Ada", "0").id();
        bank.deposit(id, Money.parse("40"));
        Account after = bank.withdraw(id, Money.parse("15"));

        assertEquals(Money.parse("25"), after.balance());
        assertEquals(List.of(EntryType.DEPOSIT, EntryType.WITHDRAWAL),
                bank.statement(id).stream().map(LedgerEntry::type).toList());
        assertEquals(Money.parse("25"), bank.statement(id).getLast().balanceAfter());
    }

    @Test
    void transferMovesMoneyAndLinksBothLegs() {
        AccountId from = open("Ada", "100").id();
        AccountId to = open("Grace", "0").id();

        TransferReceipt receipt = bank.transfer(new TransferCommand(from, to, Money.parse("30")));

        assertEquals(Money.parse("70"), receipt.from().balance());
        assertEquals(Money.parse("30"), receipt.to().balance());
        LedgerEntry out = bank.statement(from).getLast();
        LedgerEntry in = bank.statement(to).getLast();
        assertEquals(EntryType.TRANSFER_OUT, out.type());
        assertEquals(EntryType.TRANSFER_IN, in.type());
        assertEquals(receipt.reference(), out.reference());
        assertEquals(receipt.reference(), in.reference());
    }

    @Test
    void transferWritesAccountsInIdOrderWhicheverWayMoneyFlows() {
        AccountId low = open("Ada", "100").id();   // id-1
        AccountId high = open("Grace", "100").id(); // id-3 (id-2 was the ledger entry)

        bank.transfer(new TransferCommand(high, low, Money.parse("1")));
        bank.transfer(new TransferCommand(low, high, Money.parse("1")));

        assertEquals(List.of(low, high, low, high), accounts.updateOrder);
    }

    @Test
    void failedTransferChangesNothing() {
        AccountId from = open("Ada", "10").id();
        AccountId to = open("Grace", "0").id();

        assertThrows(InsufficientFundsException.class,
                () -> bank.transfer(new TransferCommand(from, to, Money.parse("10.01"))));
        assertThrows(DomainException.class,
                () -> bank.transfer(new TransferCommand(from, from, Money.parse("1"))));
        assertThrows(AccountNotFoundException.class,
                () -> bank.transfer(new TransferCommand(from, new AccountId("nope"), Money.parse("1"))));

        assertTrue(accounts.updateOrder.isEmpty());
        assertEquals(Money.parse("10"), bank.account(from).balance());
    }

    @Test
    void unknownAccountsAreReportedAsNotFound() {
        AccountId missing = new AccountId("missing");
        assertThrows(AccountNotFoundException.class, () -> bank.account(missing));
        assertThrows(AccountNotFoundException.class, () -> bank.statement(missing));
        assertThrows(AccountNotFoundException.class, () -> bank.deposit(missing, Money.parse("1")));
    }

    @Test
    void retriesConcurrentUpdatesInAFreshTransaction() {
        AccountId id = open("Ada", "0").id();
        int before = tx.started;
        accounts.conflictsToThrow = 2;

        Account after = bank.deposit(id, Money.parse("5"));

        assertEquals(Money.parse("5"), after.balance());
        assertEquals(3, tx.started - before, "two failed attempts plus one success");
        assertEquals(1, ledger.findByAccount(id).size(), "failed attempts must not write ledger entries");
    }

    @Test
    void givesUpWithConflictAfterMaxAttempts() {
        AccountId id = open("Ada", "0").id();
        accounts.conflictsToThrow = FAST_RETRIES.maxAttempts();

        ConflictException e = assertThrows(ConflictException.class, () -> bank.deposit(id, Money.parse("5")));
        assertTrue(e.getCause() instanceof ConcurrentUpdateException);
    }

    @Test
    void retryPolicyBackoffIsBoundedAndValidated() {
        RetryPolicy policy = new RetryPolicy(3, Duration.ofMillis(2), Duration.ofMillis(10));
        for (int failed = 1; failed < 40; failed++) {
            Duration d = policy.backoffAfter(failed);
            assertTrue(!d.isNegative() && d.compareTo(Duration.ofMillis(10)) <= 0, d::toString);
        }
        assertThrows(IllegalArgumentException.class, () -> new RetryPolicy(0, Duration.ZERO, Duration.ZERO));
        assertThrows(IllegalArgumentException.class,
                () -> new RetryPolicy(1, Duration.ofMillis(5), Duration.ofMillis(1)));
    }
}
