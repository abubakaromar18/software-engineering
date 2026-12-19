package dev.omar.bank.support;

import dev.omar.bank.application.port.out.IdGenerator;
import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.concurrent.atomic.AtomicLong;

/** Deterministic stand-ins for the clock and id ports. */
public final class TestSupport {

    public static final Instant NOW = Instant.parse("2026-12-19T12:00:00Z");

    private TestSupport() {}

    public static Clock fixedClock() {
        return Clock.fixed(NOW, ZoneOffset.UTC);
    }

    /** Ids "id-1", "id-2", ... in call order (thread-safe). */
    public static final class SequentialIds implements IdGenerator {
        private final AtomicLong counter = new AtomicLong();

        @Override
        public String next() {
            return "id-" + counter.incrementAndGet();
        }
    }
}
