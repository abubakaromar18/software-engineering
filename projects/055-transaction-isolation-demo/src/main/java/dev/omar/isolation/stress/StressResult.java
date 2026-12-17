package dev.omar.isolation.stress;

import java.time.Duration;

/**
 * @param committed withdrawals whose transaction committed
 * @param applied   withdrawals the final balance accounts for
 * @param retries   transactions that were aborted and run again
 */
public record StressResult(WithdrawalStrategy strategy, long committed, long applied, long retries,
                           Duration elapsed) {

    /** Withdrawals that were reported as successful but left no trace. */
    public long lost() {
        return committed - applied;
    }

    public double commitsPerSecond() {
        return committed / (elapsed.toNanos() / 1e9);
    }
}
