package dev.omar.isolation.db;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.testsupport.TestLab;
import java.sql.SQLException;
import java.util.Map;
import org.junit.jupiter.api.Test;

class LabDatabaseTest {

    @Test
    void onlyOneLabMayUseADatabaseAtATime() throws SQLException {
        try (LabDatabase first = TestLab.open()) {
            SQLException e = assertThrows(SQLException.class, TestLab::open);
            assertTrue(e.getMessage().startsWith("another isolation lab is already running"));
            long balance = first.inspect(c -> Accounts.balance(c, 1));
            assertEquals(100, balance);
        }
    }

    @Test
    void resetRestoresTheFixtures() throws SQLException {
        try (LabDatabase database = TestLab.open()) {
            database.<Integer>inspect(c -> Sql.update(c, "UPDATE accounts SET balance = 5, version = 9"));
            database.reset();
            assertEquals(new Accounts.Versioned(100, 1), database.inspect(c -> Accounts.versioned(c, 1)));
        }
    }

    @Test
    void configReadsTheEnvironmentAndHidesThePassword() {
        DatabaseConfig config = DatabaseConfig.fromEnvironment(
                Map.of("LAB_DB_URL", "jdbc:postgresql://db/x", "LAB_DB_PASSWORD", "hunter2"));
        assertEquals("jdbc:postgresql://db/x", config.url());
        assertEquals("lab", config.user());
        assertFalse(config.toString().contains("hunter2"));
    }
}
