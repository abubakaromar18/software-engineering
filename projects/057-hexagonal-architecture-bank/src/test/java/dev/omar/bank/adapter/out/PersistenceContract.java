package dev.omar.bank.adapter.out;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.in.ConflictException;
import dev.omar.bank.application.port.in.OpenAccountUseCase.OpenAccountCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferCommand;
import dev.omar.bank.application.port.out.ConcurrentUpdateException;
import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.config.Wiring;
import dev.omar.bank.config.Wiring.PersistencePorts;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.InsufficientFundsException;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.LedgerEntry.EntryType;
import dev.omar.bank.domain.Money;
import dev.omar.bank.support.TestSupport;
import dev.omar.bank.support.TestSupport.SequentialIds;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.ThreadLocalRandom;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Supplier;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

/**
 * Contract tests for the driven persistence ports. Every adapter (in-memory, JDBC, ...) runs this
 * same suite, which is what makes them genuinely interchangeable rather than "probably similar".
 */
public abstract class PersistenceContract {

    protected PersistencePorts ports;

    /** Fresh, empty persistence for each test. */
    protected abstract PersistencePorts createPorts();

    @BeforeEach
    void setUpPorts() {
        ports = createPorts();
    }

    private <T> T tx(Supplier<T> work) {
        return ports.transactions().inTransaction(work);
    }

    private static Account newAccount(String id) {
        return Account.open(new AccountId(id), "Owner " + id, Money.parse("20"));
    }

    private static LedgerEntry entry(String id, String account, String amount) {
        return new LedgerEntry(id, new AccountId(account), EntryType.DEPOSIT, Money.parse(amount),
                Money.parse(amount), TestSupport.NOW, "ref-" + id);
    }

    @Test
    void insertedAccountsRoundTrip() {
        Account saved = tx(() -> ports.accounts().insert(newAccount("a1")));
        assertEquals(1, saved.version());

        Optional<Account> loaded = tx(() -> ports.accounts().findById(new AccountId("a1")));
        assertEquals(Optional.of(saved), loaded);
        assertEquals(Optional.empty(), tx(() -> ports.accounts().findById(new AccountId("zz"))));
    }

    @Test
    void updateBumpsVersionAndRejectsStaleCopies() {
        Account v1 = tx(() -> ports.accounts().insert(newAccount("a1")));
        Account v2 = tx(() -> ports.accounts().update(v1.deposit(Money.parse("5"))));
        assertEquals(2, v2.version());
        assertEquals(Money.parse("5"), v2.balance());

        // v1 is now stale: somebody else wrote after it was read.
        assertThrows(ConcurrentUpdateException.class,
                () -> tx(() -> ports.accounts().update(v1.deposit(Money.parse("1")))));
        assertThrows(ConcurrentUpdateException.class,
                () -> tx(() -> ports.accounts().update(newAccount("ghost"))));
        assertEquals(Money.parse("5"), tx(() -> ports.accounts().findById(v1.id())).orElseThrow().balance());
    }

    @Test
    void ledgerKeepsInsertionOrderPerAccount() {
        tx(() -> ports.accounts().insert(newAccount("a1")));
        tx(() -> ports.accounts().insert(newAccount("a2")));
        LedgerRepository ledger = ports.ledger();
        tx(() -> {
            ledger.append(entry("e3", "a1", "3"));
            ledger.append(entry("e1", "a2", "1"));
            ledger.append(entry("e2", "a1", "2"));
            return null;
        });

        List<LedgerEntry> a1 = tx(() -> ledger.findByAccount(new AccountId("a1")));
        assertEquals(List.of("e3", "e2"), a1.stream().map(LedgerEntry::id).toList());
        assertEquals(entry("e3", "a1", "3"), a1.getFirst(), "every field must survive the round trip");
    }

    @Test
    void failedUnitOfWorkRollsBackEveryWrite() {
        tx(() -> ports.accounts().insert(newAccount("a1")));
        RuntimeException boom = new IllegalStateException("boom");

        RuntimeException thrown = assertThrows(IllegalStateException.class, () -> tx(() -> {
            Account current = ports.accounts().findById(new AccountId("a1")).orElseThrow();
            ports.accounts().update(current.deposit(Money.parse("99")));
            ports.accounts().insert(newAccount("a2"));
            ports.ledger().append(entry("e1", "a1", "99"));
            throw boom;
        }));

        assertEquals(boom, thrown);
        Account a1 = tx(() -> ports.accounts().findById(new AccountId("a1"))).orElseThrow();
        assertEquals(Money.ZERO, a1.balance());
        assertEquals(1, a1.version());
        assertTrue(tx(() -> ports.accounts().findById(new AccountId("a2"))).isEmpty());
        assertTrue(tx(() -> ports.ledger().findByAccount(new AccountId("a1"))).isEmpty());
    }

    @Test
    void nestedTransactionsJoinTheOuterOne() {
        assertThrows(IllegalStateException.class, () -> tx(() -> {
            tx(() -> ports.accounts().insert(newAccount("inner")));
            throw new IllegalStateException("outer fails after inner 'committed'");
        }));
        assertTrue(tx(() -> ports.accounts().findById(new AccountId("inner"))).isEmpty());
    }

    @Test
    void repositoriesRefuseToRunOutsideATransaction() {
        assertThrows(IllegalStateException.class, () -> ports.accounts().findById(new AccountId("a1")));
    }

    /**
     * End-to-end through the real service: hammer a few accounts with random transfers from many
     * threads. Whatever the interleaving, money is neither created nor destroyed and every
     * balance matches its ledger.
     */
    @Test
    void concurrentTransfersConserveMoney() throws Exception {
        BankingOperations bank = Wiring.bank(ports, new SequentialIds(), TestSupport.fixedClock());
        List<AccountId> ids = new ArrayList<>();
        for (int i = 0; i < 4; i++) {
            ids.add(bank.open(new OpenAccountCommand("owner" + i, Money.parse("100"), Money.ZERO)).id());
        }

        AtomicInteger succeeded = new AtomicInteger();
        int threads = 6;
        int transfersPerThread = 40;
        try (ExecutorService pool = Executors.newFixedThreadPool(threads)) {
            List<Future<?>> futures = new ArrayList<>();
            for (int t = 0; t < threads; t++) {
                futures.add(pool.submit(() -> {
                    ThreadLocalRandom random = ThreadLocalRandom.current();
                    for (int i = 0; i < transfersPerThread; i++) {
                        AccountId from = ids.get(random.nextInt(ids.size()));
                        AccountId to = ids.get(random.nextInt(ids.size()));
                        if (from.equals(to)) {
                            continue;
                        }
                        try {
                            bank.transfer(new TransferCommand(from, to, Money.ofCents(random.nextInt(1, 2_000))));
                            succeeded.incrementAndGet();
                        } catch (InsufficientFundsException | ConflictException expected) {
                            // Legitimate outcomes under contention: not enough money, or "busy, retry later".
                            // Neither may leave a partial write behind, which the checks below verify.
                        }
                    }
                    return null;
                }));
            }
            for (Future<?> f : futures) {
                f.get();
            }
        }

        Money total = Money.ZERO;
        for (AccountId id : ids) {
            Account account = bank.account(id);
            List<LedgerEntry> statement = bank.statement(id);
            assertEquals(account.balance(), statement.getLast().balanceAfter(), "ledger tail matches balance");
            assertTrue(!account.balance().isNegative(), "no overdraft was granted");
            total = total.plus(account.balance());
        }
        assertEquals(Money.parse("400"), total);
        assertTrue(succeeded.get() > 0, "some transfers must get through");
    }
}
