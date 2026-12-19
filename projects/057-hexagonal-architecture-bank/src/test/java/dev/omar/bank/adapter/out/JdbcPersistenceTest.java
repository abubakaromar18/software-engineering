package dev.omar.bank.adapter.out;

import static org.junit.jupiter.api.Assertions.assertThrows;

import dev.omar.bank.adapter.out.jdbc.ConnectionFactory;
import dev.omar.bank.adapter.out.jdbc.PersistenceException;
import dev.omar.bank.adapter.out.jdbc.SchemaInitializer;
import dev.omar.bank.config.Wiring;
import dev.omar.bank.config.Wiring.PersistencePorts;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.LedgerEntry.EntryType;
import dev.omar.bank.domain.Money;
import dev.omar.bank.support.TestSupport;
import java.util.UUID;
import org.junit.jupiter.api.Test;

/**
 * Runs the persistence contract against the JDBC adapter on an embedded H2 database. The schema
 * is portable SQL, so the same adapter runs against PostgreSQL (see docker-compose.yml).
 */
class JdbcPersistenceTest extends PersistenceContract {

    @Override
    protected PersistencePorts createPorts() {
        String url = "jdbc:h2:mem:" + UUID.randomUUID() + ";DB_CLOSE_DELAY=-1;LOCK_TIMEOUT=10000";
        return Wiring.jdbc(ConnectionFactory.driverManager(url, "sa", ""));
    }

    @Test
    void schemaIsIdempotent() {
        String url = "jdbc:h2:mem:" + UUID.randomUUID() + ";DB_CLOSE_DELAY=-1";
        ConnectionFactory connections = ConnectionFactory.driverManager(url, "sa", "");
        SchemaInitializer.apply(connections);
        SchemaInitializer.apply(connections);
    }

    @Test
    void databaseConstraintsBackUpTheDomain() {
        // A ledger row for an account that does not exist violates the foreign key.
        LedgerEntry orphan = new LedgerEntry("e1", new AccountId("nobody"), EntryType.DEPOSIT,
                Money.parse("1"), Money.parse("1"), TestSupport.NOW, "ref");
        assertThrows(PersistenceException.class, () -> ports.transactions().inTransaction(() -> {
            ports.ledger().append(orphan);
            return null;
        }));
    }
}
