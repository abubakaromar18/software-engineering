package dev.omar.isolation.stress;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.tx.RetryPolicy;
import dev.omar.isolation.tx.TransactionRunner;
import java.sql.Connection;
import java.sql.SQLException;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.BrokenBarrierException;
import java.util.concurrent.Callable;
import java.util.concurrent.CyclicBarrier;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.ThreadLocalRandom;

/**
 * Many clients withdraw 1 from the same account at full speed.
 *
 * <p>The scripted experiments prove what <em>can</em> happen; this shows what it costs to prevent it
 * when every transaction wants the same row, which is the worst case for the retrying strategies.
 */
public final class HotAccountStress {
    private static final int ACCOUNT = 1;
    private static final RetryPolicy POLICY =
            new RetryPolicy(1_000, Duration.ofMillis(1), Duration.ofMillis(20));

    private final LabDatabase database;
    private final int workers;
    private final int withdrawalsPerWorker;

    public HotAccountStress(LabDatabase database, int workers, int withdrawalsPerWorker) {
        if (workers < 1 || withdrawalsPerWorker < 1) {
            throw new IllegalArgumentException("workers and withdrawals must be positive");
        }
        this.database = database;
        this.workers = workers;
        this.withdrawalsPerWorker = withdrawalsPerWorker;
    }

    public StressResult run(WithdrawalStrategy strategy) throws SQLException, InterruptedException {
        long total = (long) workers * withdrawalsPerWorker;
        database.reset();
        database.<Void>inspect(c -> {
            Accounts.setBalance(c, ACCOUNT, total);
            return null;
        });

        CyclicBarrier start = new CyclicBarrier(workers + 1);
        long retries = 0;
        long startedAt;
        try (Connections connections = Connections.open(database, workers);
             ExecutorService pool = Executors.newFixedThreadPool(workers)) {
            List<Future<Long>> running = new ArrayList<>();
            for (Connection connection : connections.all()) {
                running.add(pool.submit(worker(strategy, connection, start)));
            }
            awaitStart(start);
            startedAt = System.nanoTime();
            for (Future<Long> worker : running) {
                retries += retriesOf(worker);
            }
        }
        Duration elapsed = Duration.ofNanos(System.nanoTime() - startedAt);
        long applied = total - database.inspect(c -> Accounts.balance(c, ACCOUNT));
        return new StressResult(strategy, total, applied, retries, elapsed);
    }

    /** Performs this worker's share of the withdrawals and returns the number of retries. */
    private Callable<Long> worker(WithdrawalStrategy strategy, Connection connection, CyclicBarrier start) {
        return () -> {
            TransactionRunner runner =
                    new TransactionRunner(POLICY, Thread::sleep, ThreadLocalRandom.current());
            start.await();
            long retries = 0;
            for (int i = 0; i < withdrawalsPerWorker; i++) {
                retries += runner.run(connection, strategy.level(), c -> {
                    strategy.withdraw(c, ACCOUNT, 1);
                    return null;
                }).attempts() - 1;
            }
            return retries;
        };
    }

    private static void awaitStart(CyclicBarrier start) throws InterruptedException {
        try {
            start.await();
        } catch (BrokenBarrierException e) {
            throw new IllegalStateException("a worker failed before starting", e);
        }
    }

    private static long retriesOf(Future<Long> worker) throws SQLException, InterruptedException {
        try {
            return worker.get();
        } catch (ExecutionException e) {
            if (e.getCause() instanceof SQLException sqlException) {
                throw sqlException;
            }
            throw new IllegalStateException("worker failed", e.getCause());
        }
    }

    /** The workers' connections, opened up front so connecting is not part of the measurement. */
    private record Connections(List<Connection> all) implements AutoCloseable {

        static Connections open(LabDatabase database, int count) throws SQLException {
            Connections connections = new Connections(new ArrayList<>());
            try {
                for (int i = 0; i < count; i++) {
                    connections.all.add(database.connect("lab-stress-" + i));
                }
                return connections;
            } catch (SQLException e) {
                connections.close();
                throw e;
            }
        }

        @Override
        public void close() throws SQLException {
            for (Connection connection : all) {
                connection.close();
            }
        }
    }
}
