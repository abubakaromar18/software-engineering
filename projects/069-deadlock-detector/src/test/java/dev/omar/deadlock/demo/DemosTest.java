package dev.omar.deadlock.demo;

import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class DemosTest {

    private static final Duration TIMEOUT = Duration.ofSeconds(30);
    private final List<String> out = new CopyOnWriteArrayList<>();

    @Test
    void transferDemoDeadlocksOnEveryRunAndRecovers() throws InterruptedException {
        TransferDemo.Result result = new TransferDemo(40, Duration.ofMillis(10), TIMEOUT, out::add).run();

        assertEquals(80, result.transfersCompleted());
        assertEquals(result.totalBefore(), result.totalAfter(), "money is conserved");
        assertTrue(result.deadlocksDetected() >= 1, "the staged deadlock is always caught");
        assertEquals(result.deadlocksDetected(), result.victimRetries(), "every deadlock cost exactly one retry");
        assertTrue(out.get(0).startsWith("Deadlock detected (2 threads):"), out.get(0));
    }

    @Test
    void philosophersDemoAvoidsTheStagedDeadlockAndEveryoneEats() throws InterruptedException {
        PhilosophersDemo.Result result = new PhilosophersDemo(5, 25, TIMEOUT, out::add).run();

        assertEquals(125, result.mealsEaten());
        assertTrue(result.deadlocksAvoided() >= 1);
        assertTrue(result.firstRefusal().contains("waiting would deadlock"), result.firstRefusal());
    }

    @Test
    void demosValidateTheirArguments() {
        assertThrows(IllegalArgumentException.class, () -> new TransferDemo(0, Duration.ofMillis(10), TIMEOUT, out::add));
        assertThrows(IllegalArgumentException.class, () -> new PhilosophersDemo(1, 1, TIMEOUT, out::add));
        assertThrows(IllegalArgumentException.class, () -> new PhilosophersDemo(3, 0, TIMEOUT, out::add));
    }
}
