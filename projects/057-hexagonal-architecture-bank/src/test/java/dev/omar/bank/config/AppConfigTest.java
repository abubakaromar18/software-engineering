package dev.omar.bank.config;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;

import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.in.OpenAccountUseCase.OpenAccountCommand;
import dev.omar.bank.domain.Money;
import java.util.Map;
import java.util.UUID;
import org.junit.jupiter.api.Test;

class AppConfigTest {

    @Test
    void defaultsToRestWithInMemoryPersistence() {
        AppConfig config = AppConfig.from(new String[0], Map.of());
        assertEquals(AppConfig.Mode.REST, config.mode());
        assertEquals(AppConfig.Persistence.MEMORY, config.persistence());
        assertEquals(AppConfig.DEFAULT_PORT, config.port());
    }

    @Test
    void argumentsOverrideEnvironment() {
        AppConfig config = AppConfig.from(
                new String[] {"--persistence=jdbc", "--port=9000"},
                Map.of("BANK_MODE", "cli", "BANK_PERSISTENCE", "memory", "BANK_JDBC_URL", "jdbc:h2:mem:x",
                        "BANK_JDBC_PASSWORD", "hunter2", "UNRELATED", "ignored"));
        assertEquals(AppConfig.Mode.CLI, config.mode());
        assertEquals(AppConfig.Persistence.JDBC, config.persistence());
        assertEquals("jdbc:h2:mem:x", config.jdbcUrl());
        assertEquals(9000, config.port());
        assertFalse(config.toString().contains("hunter2"), "password must not be logged");
    }

    @Test
    void rejectsBadInput() {
        assertThrows(IllegalArgumentException.class, () -> AppConfig.from(new String[] {"--mode=grpc"}, Map.of()));
        assertThrows(IllegalArgumentException.class, () -> AppConfig.from(new String[] {"--port=http"}, Map.of()));
        assertThrows(IllegalArgumentException.class, () -> AppConfig.from(new String[] {"--port=70000"}, Map.of()));
        assertThrows(IllegalArgumentException.class, () -> AppConfig.from(new String[] {"rest"}, Map.of()));
        assertThrows(IllegalArgumentException.class, () -> AppConfig.from(new String[] {"--help"}, Map.of()));
    }

    @Test
    void wiringProducesAWorkingBankForEachPersistence() {
        String url = "jdbc:h2:mem:" + UUID.randomUUID() + ";DB_CLOSE_DELAY=-1";
        for (String persistence : new String[] {"memory", "jdbc"}) {
            AppConfig config = AppConfig.from(new String[] {"--persistence=" + persistence, "--jdbc-url=" + url}, Map.of());
            BankingOperations bank = Wiring.bank(config);
            var account = bank.open(new OpenAccountCommand("Ada", Money.parse("12.34"), Money.ZERO));
            assertEquals(Money.parse("12.34"), bank.account(account.id()).balance(), persistence);
        }
    }
}
