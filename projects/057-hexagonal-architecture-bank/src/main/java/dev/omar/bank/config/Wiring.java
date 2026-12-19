package dev.omar.bank.config;

import dev.omar.bank.adapter.out.id.UuidIdGenerator;
import dev.omar.bank.adapter.out.jdbc.ConnectionFactory;
import dev.omar.bank.adapter.out.jdbc.JdbcAccountRepository;
import dev.omar.bank.adapter.out.jdbc.JdbcLedgerRepository;
import dev.omar.bank.adapter.out.jdbc.JdbcTransactionManager;
import dev.omar.bank.adapter.out.jdbc.SchemaInitializer;
import dev.omar.bank.adapter.out.memory.InMemoryAccountRepository;
import dev.omar.bank.adapter.out.memory.InMemoryLedgerRepository;
import dev.omar.bank.adapter.out.memory.InMemoryStore;
import dev.omar.bank.adapter.out.memory.InMemoryTransactionManager;
import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.out.AccountRepository;
import dev.omar.bank.application.port.out.IdGenerator;
import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.application.port.out.TransactionManager;
import dev.omar.bank.application.service.BankService;
import java.time.Clock;

/**
 * The composition root: the only place that knows concrete adapter classes. Swapping persistence
 * is a one-line config change because the core only ever sees the ports.
 */
public final class Wiring {

    /** The three driven ports that must always be swapped together. */
    public record PersistencePorts(AccountRepository accounts, LedgerRepository ledger, TransactionManager transactions) {}

    private Wiring() {}

    public static BankingOperations bank(AppConfig config) {
        return bank(persistence(config), new UuidIdGenerator(), Clock.systemUTC());
    }

    public static BankingOperations bank(PersistencePorts ports, IdGenerator ids, Clock clock) {
        return new BankService(ports.accounts(), ports.ledger(), ports.transactions(), ids, clock);
    }

    public static PersistencePorts persistence(AppConfig config) {
        return switch (config.persistence()) {
            case MEMORY -> inMemory();
            case JDBC -> jdbc(ConnectionFactory.driverManager(config.jdbcUrl(), config.jdbcUser(), config.jdbcPassword()));
        };
    }

    public static PersistencePorts inMemory() {
        InMemoryStore store = new InMemoryStore();
        return new PersistencePorts(
                new InMemoryAccountRepository(store),
                new InMemoryLedgerRepository(store),
                new InMemoryTransactionManager(store));
    }

    public static PersistencePorts jdbc(ConnectionFactory connections) {
        SchemaInitializer.apply(connections);
        JdbcTransactionManager tx = new JdbcTransactionManager(connections);
        return new PersistencePorts(new JdbcAccountRepository(tx), new JdbcLedgerRepository(tx), tx);
    }
}
