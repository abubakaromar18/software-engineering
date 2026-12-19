package dev.omar.bank.application.port.out;

/** Driven port for unique identifiers, so tests can make them deterministic. */
public interface IdGenerator {

    String next();
}
