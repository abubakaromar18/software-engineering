package dev.omar.isolation.stress;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.testsupport.TestLab;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.EnumSource;

class HotAccountStressTest {

    @ParameterizedTest
    @EnumSource(value = WithdrawalStrategy.class, names = "NAIVE", mode = EnumSource.Mode.EXCLUDE)
    void safeStrategiesNeverLoseAWithdrawal(WithdrawalStrategy strategy) throws Exception {
        try (LabDatabase database = TestLab.open()) {
            StressResult result = new HotAccountStress(database, 6, 40).run(strategy);
            assertTrue(strategy.isSafe());
            assertEquals(240, result.committed());
            assertEquals(0, result.lost());
        }
    }

    /** With one client there is no concurrency, so even the naive strategy is right. */
    @Test
    void naiveStrategyIsCorrectWhenAlone() throws Exception {
        try (LabDatabase database = TestLab.open()) {
            StressResult result = new HotAccountStress(database, 1, 20).run(WithdrawalStrategy.NAIVE);
            assertEquals(0, result.lost());
            assertEquals(0, result.retries());
        }
    }

    @Test
    void rejectsAnEmptyWorkload() throws Exception {
        try (LabDatabase database = TestLab.open()) {
            assertThrows(IllegalArgumentException.class, () -> new HotAccountStress(database, 0, 1));
            assertThrows(IllegalArgumentException.class, () -> new HotAccountStress(database, 1, 0));
        }
    }
}
