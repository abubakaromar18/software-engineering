package dev.omar.isolation.tx;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.time.Duration;
import java.util.HashSet;
import java.util.Random;
import java.util.Set;
import org.junit.jupiter.api.Test;

class RetryPolicyTest {
    private static final RetryPolicy POLICY = new RetryPolicy(5, Duration.ofMillis(10), Duration.ofMillis(50));

    @Test
    void ceilingDoublesUntilItReachesTheMaximum() {
        assertEquals(Duration.ofMillis(10), POLICY.ceiling(1));
        assertEquals(Duration.ofMillis(20), POLICY.ceiling(2));
        assertEquals(Duration.ofMillis(40), POLICY.ceiling(3));
        assertEquals(Duration.ofMillis(50), POLICY.ceiling(4));
        assertEquals(Duration.ofMillis(50), POLICY.ceiling(10_000), "must not overflow");
    }

    @Test
    void delayIsSpreadBetweenZeroAndTheCeiling() {
        Random random = new Random(42);
        Set<Duration> delays = new HashSet<>();
        for (int i = 0; i < 200; i++) {
            Duration delay = POLICY.delay(2, random);
            assertTrue(!delay.isNegative() && delay.compareTo(POLICY.ceiling(2)) <= 0, () -> "out of range: " + delay);
            delays.add(delay);
        }
        assertTrue(delays.size() > 100, "delays should differ, or rivals would collide again");
    }

    @Test
    void rejectsNonsense() {
        Duration tenMillis = Duration.ofMillis(10);
        assertThrows(IllegalArgumentException.class, () -> new RetryPolicy(0, tenMillis, tenMillis));
        assertThrows(IllegalArgumentException.class, () -> new RetryPolicy(1, Duration.ZERO, tenMillis));
        assertThrows(IllegalArgumentException.class, () -> new RetryPolicy(1, tenMillis, Duration.ofMillis(9)));
    }
}
