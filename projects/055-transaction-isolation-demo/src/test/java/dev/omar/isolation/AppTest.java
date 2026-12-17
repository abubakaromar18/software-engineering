package dev.omar.isolation;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.db.DatabaseConfig;
import dev.omar.isolation.testsupport.TestLab;
import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

class AppTest {
    private static final DatabaseConfig UNREACHABLE =
            new DatabaseConfig("jdbc:postgresql://127.0.0.1:1/none", "nobody", "hunter2");

    private final ByteArrayOutputStream out = new ByteArrayOutputStream();
    private final ByteArrayOutputStream err = new ByteArrayOutputStream();

    @ParameterizedTest
    @ValueSource(strings = {"", "dance", "show", "show a b", "show no/such", "list x", "matrix x",
            "stress zero", "stress 0", "stress 2 -1", "stress 1 2 3"})
    void wrongUsageExplainsItselfWithoutTouchingTheDatabase(String commandLine) throws Exception {
        assertEquals(App.USAGE_ERROR, run(UNREACHABLE, commandLine));
        assertTrue(text(err).contains("usage: isolation-lab"));
        assertEquals("", text(out));
    }

    @Test
    void listNeedsNoDatabase() throws Exception {
        assertEquals(App.OK, run(UNREACHABLE, "list"));
        assertTrue(text(out).contains("write-skew/serializable"));
    }

    @Test
    void unreachableDatabaseIsReportedWithoutThePassword() throws Exception {
        assertEquals(App.DATABASE_ERROR, run(UNREACHABLE, "matrix"));
        assertTrue(text(err).contains("127.0.0.1:1/none"));
        assertFalse(text(err).contains("hunter2"));
    }

    @Test
    void matrixReportsNoSurprises() throws Exception {
        assertEquals(App.OK, run(TestLab.config(), "matrix"));
        assertTrue(text(out).contains(" 0 unexpected"));
    }

    @Test
    void showPrintsTheTimeline() throws Exception {
        assertEquals(App.OK, run(TestLab.config(), "show lost-update/read-committed"));
        assertTrue(text(out).contains("ANOMALY: 100 - 30 - 50 should leave 20; the account holds 50"));
    }

    @Test
    void stressComparesEveryStrategy() throws Exception {
        assertEquals(App.OK, run(TestLab.config(), "stress 3 10"));
        assertTrue(text(out).contains("3 workers, 10 withdrawals each"));
        assertTrue(text(out).contains("atomic update"));
    }

    private int run(DatabaseConfig config, String commandLine) throws InterruptedException {
        List<String> args = commandLine.isEmpty() ? List.of() : List.of(commandLine.split(" "));
        return new App(config, print(out), print(err)).run(args);
    }

    private static PrintStream print(ByteArrayOutputStream target) {
        return new PrintStream(target, true, StandardCharsets.UTF_8);
    }

    private static String text(ByteArrayOutputStream stream) {
        return stream.toString(StandardCharsets.UTF_8);
    }
}
