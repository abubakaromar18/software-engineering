package dev.omar.bank.application.port.out;

import java.util.function.Supplier;

/**
 * Driven port for units of work. The application decides <em>what</em> must be atomic; the
 * adapter decides <em>how</em> (a JDBC transaction, a lock plus snapshot, ...).
 *
 * <p>If {@code work} throws, every write it made is undone and the exception propagates.
 * Nested calls join the outer transaction.
 */
public interface TransactionManager {

    <T> T inTransaction(Supplier<T> work);
}
