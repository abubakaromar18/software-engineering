package dev.omar.isolation.tx;

import java.time.Duration;

/** Waiting, as a dependency, so tests of the retry loop do not really wait. */
@FunctionalInterface
public interface Sleeper {
    void sleep(Duration duration) throws InterruptedException;
}
