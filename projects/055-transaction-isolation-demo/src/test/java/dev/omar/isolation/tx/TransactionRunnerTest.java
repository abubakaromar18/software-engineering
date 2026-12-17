package dev.omar.isolation.tx;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.db.Sql;
import dev.omar.isolation.db.StaleVersionException;
import dev.omar.isolation.testsupport.TestLab;
import java.sql.Connection;
import java.sql.SQLException;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Random;
import java.util.concurrent.CyclicBarrier;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

class TransactionRunnerTest {
    private static final int ALICE = 1;

    private final List<Duration> sleeps = new ArrayList<>();
    private final TransactionRunner runner = new TransactionRunner(
            new RetryPolicy(3, Duration.ofMillis(1), Duration.ofMillis(5)), sleeps::add, new Random(1));
    private LabDatabase database;
    private Connection connection;

    @BeforeEach
    void open() throws SQLException {
        database = TestLab.open();
        connection = database.connect("runner-test");
    }

    @AfterEach
    void close() throws SQLException {
        connection.close();
        database.close();
    }

    @Test
    void commitsAndReportsASingleAttempt() throws Exception {
        TransactionRunner.Result<String> result = runner.run(connection, IsolationLevel.SERIALIZABLE, c -> {
            Accounts.setBalance(c, ALICE, 7);
            return Sql.one(c, row -> row.getString(1), "SHOW transaction_isolation");
        });

        assertEquals(new TransactionRunner.Result<>("serializable", 1), result);
        assertEquals(7, committedBalance());
        assertEquals(List.of(), sleeps);
    }

    @Test
    void rollsBackAndRepeatsTheWholeTransactionAfterAConflict() throws Exception {
        AtomicInteger calls = new AtomicInteger();

        int attempts = runner.run(connection, IsolationLevel.REPEATABLE_READ, c -> {
            long seen = Accounts.balance(c, ALICE);
            if (calls.incrementAndGet() == 1) {
                // Another client changes the row between this transaction's read and its write.
                database.<Void>inspect(other -> {
                    Accounts.setBalance(other, ALICE, 70);
                    return null;
                });
            }
            Accounts.setBalance(c, ALICE, seen - 50);
            return null;
        }).attempts();

        assertEquals(2, attempts);
        assertEquals(1, sleeps.size());
        assertEquals(20, committedBalance(), "the second attempt must read the balance again");
    }

    @Test
    void givesUpAfterTheLastAttempt() {
        AtomicInteger calls = new AtomicInteger();
        assertThrows(StaleVersionException.class, () ->
                runner.run(connection, IsolationLevel.READ_COMMITTED, c -> {
                    calls.incrementAndGet();
                    throw new StaleVersionException(ALICE, 1);
                }));
        assertEquals(3, calls.get());
        assertEquals(2, sleeps.size(), "no point in waiting after the last attempt");
    }

    @Test
    void doesNotRetryErrorsThatWouldHappenAgain() throws SQLException {
        AtomicInteger calls = new AtomicInteger();
        SQLException error = assertThrows(SQLException.class, () ->
                runner.run(connection, IsolationLevel.READ_COMMITTED, c -> {
                    calls.incrementAndGet();
                    Accounts.withdrawAtomically(c, ALICE, 101); // violates CHECK (balance >= 0)
                    return null;
                }));
        assertEquals("23514", error.getSQLState());
        assertEquals(1, calls.get());
        assertEquals(100, committedBalance());
    }

    @Test
    void rollsBackWhenTheWorkThrowsAnUncheckedException() throws SQLException {
        IllegalStateException failure = new IllegalStateException("business rule");
        assertSame(failure, assertThrows(IllegalStateException.class, () ->
                runner.run(connection, IsolationLevel.READ_COMMITTED, c -> {
                    Accounts.setBalance(c, ALICE, 1);
                    throw failure;
                })));
        assertEquals(100, committedBalance());
    }

    @Test
    void recoversFromARealDeadlock() throws Exception {
        database.<Integer>inspect(c ->
                Sql.update(c, "INSERT INTO accounts (id, owner, balance) VALUES (2, 'Bob', 100)"));
        CyclicBarrier bothHoldOneLock = new CyclicBarrier(2);

        int attempts;
        try (ExecutorService pool = Executors.newFixedThreadPool(2)) {
            Future<Integer> oneWay = pool.submit(() -> transfer(1, 2, bothHoldOneLock));
            Future<Integer> otherWay = pool.submit(() -> transfer(2, 1, bothHoldOneLock));
            attempts = oneWay.get() + otherWay.get();
        }

        assertEquals(3, attempts, "one transaction is chosen as the victim and runs a second time");
        assertEquals(100, committedBalance());
    }

    /** Locks the two accounts in the order given, which is exactly how deadlocks are made. */
    private int transfer(int from, int to, CyclicBarrier bothHoldOneLock) throws Exception {
        TransactionRunner ownRunner = new TransactionRunner(
                new RetryPolicy(3, Duration.ofMillis(1), Duration.ofMillis(5)), Thread::sleep, new Random(1));
        AtomicInteger calls = new AtomicInteger();
        try (Connection own = database.connect("transfer")) {
            return ownRunner.run(own, IsolationLevel.READ_COMMITTED, c -> {
                Accounts.withdrawAtomically(c, from, 10);
                if (calls.incrementAndGet() == 1) {
                    await(bothHoldOneLock);
                }
                Accounts.withdrawAtomically(c, to, -10);
                return null;
            }).attempts();
        }
    }

    private static void await(CyclicBarrier barrier) {
        try {
            barrier.await();
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    private long committedBalance() throws SQLException {
        assertTrue(connection.isValid(1));
        return database.inspect(c -> Accounts.balance(c, ALICE));
    }
}
