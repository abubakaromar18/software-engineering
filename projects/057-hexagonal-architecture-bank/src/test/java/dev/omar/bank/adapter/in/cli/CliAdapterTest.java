package dev.omar.bank.adapter.in.cli;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.bank.config.Wiring;
import dev.omar.bank.support.TestSupport;
import dev.omar.bank.support.TestSupport.SequentialIds;
import java.io.BufferedReader;
import java.io.PrintWriter;
import java.io.StringReader;
import java.io.StringWriter;
import java.util.List;
import org.junit.jupiter.api.Test;

class CliAdapterTest {

    private static String session(String script) {
        var bank = Wiring.bank(Wiring.inMemory(), new SequentialIds(), TestSupport.fixedClock());
        StringWriter output = new StringWriter();
        new CliAdapter(bank, new BufferedReader(new StringReader(script)), new PrintWriter(output), false).run();
        return output.toString();
    }

    @Test
    void scriptedSession() {
        // SequentialIds: account id-1 (+ entry id-2), account id-3, then per-operation ids.
        String out = session("""
                open "Ada Lovelace" 100
                open Grace 0 50
                transfer id-1 id-3 30
                withdraw id-3 70
                balance id-3
                statement id-3
                quit
                deposit id-1 1
                """);

        assertTrue(out.contains("opened id-1 for Ada Lovelace, balance 100.00"), out);
        assertTrue(out.contains("opened id-3 for Grace, balance 0.00"), out);
        assertTrue(out.contains(": id-1 now 70.00, id-3 now 30.00"), out);
        assertTrue(out.contains("withdrew: id-3 balance -40.00, available 10.00"), out);
        assertTrue(out.contains("TRANSFER_IN  +     30.00  balance      30.00"), out);
        assertTrue(out.contains("available 10.00 (overdraft 50.00)"), out);
        assertTrue(out.strip().endsWith("bye"), "nothing after quit runs");
    }

    @Test
    void reportsErrorsAndKeepsGoing() {
        String out = session("""
                withdraw nope 1
                open Ada 5
                withdraw id-1 6
                deposit id-1 abc
                deposit id-1
                fly
                open "unterminated
                balance id-1
                """);
        List<String> lines = out.lines().toList();
        assertEquals("error: account nope not found", lines.get(0));
        assertTrue(lines.get(2).startsWith("error: account id-1 cannot withdraw 6.00; available 5.00"));
        assertEquals("error: not a valid amount: 'abc'", lines.get(3));
        assertEquals("error: usage: deposit <account> <amount>", lines.get(4));
        assertEquals("error: unknown command 'fly' (try 'help')", lines.get(5));
        assertEquals("error: unterminated quote", lines.get(6));
        assertEquals("balance: id-1 balance 5.00, available 5.00", lines.get(7));
    }

    @Test
    void helpAndBlankLines() {
        String out = session("\n   \nhelp\n");
        assertEquals(CliAdapter.HELP + System.lineSeparator(), out);
    }

    @Test
    void tokenizerHonoursQuotes() {
        assertEquals(List.of("open", "Ada Lovelace", "10"), CommandLine.tokenize("  open \"Ada Lovelace\"   10 "));
        assertEquals(List.of("open", "", "1"), CommandLine.tokenize("open \"\" 1"));
        assertThrows(IllegalArgumentException.class, () -> CommandLine.tokenize("open \"Ada"));
    }
}
