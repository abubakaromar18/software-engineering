package dev.omar.deadlock.demo;

/**
 * A hook a demo calls between taking its first and second lock. The demos use it to force the
 * one interleaving that deadlocks, so the deadlock happens on every run instead of now and then.
 */
@FunctionalInterface
interface Checkpoint {

    Checkpoint NONE = () -> { };

    void reached() throws InterruptedException;
}
