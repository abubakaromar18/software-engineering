package cart

import cart.cli.Cli
import java.io.ByteArrayOutputStream
import java.io.PrintStream
import java.nio.file.Files
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CliTest {
    private val dir = tempDir()

    private data class Run(val code: Int, val out: String, val err: String)

    private fun cli(vararg args: String): Run {
        val out = ByteArrayOutputStream()
        val err = ByteArrayOutputStream()
        val code = Cli(PrintStream(out, true), PrintStream(err, true), env = mapOf("CART_DATA_DIR" to dir.toString()))
            .run(listOf("--snapshot-every", "3") + args)
        return Run(code, out.toString(), err.toString())
    }

    @Test
    fun `a full session persists across invocations`() {
        assertEquals(0, cli("open", "web-1", "alice").code)
        assertEquals(0, cli("add", "web-1", "mug-001", "2").code)
        val third = cli("add", "web-1", "PEN-004")
        assertTrue(third.out, "snapshot saved at v3" in third.out)
        assertEquals(0, cli("coupon", "web-1", "holiday25").code)

        val show = cli("show", "web-1")
        assertTrue(show.out, "loaded from: snapshot@v3 + 1 event(s)" in show.out)
        assertTrue(show.out, "\$22.49" in show.out) // 2999 - 25% (750, rounded half-up)
        assertEquals(0, cli("checkout", "web-1").code)

        val history = cli("history", "web-1").out.lines().filter { it.isNotBlank() }
        assertEquals(5, history.size)
        assertTrue(history.last(), "CartCheckedOut" in history.last())

        val report = cli("report").out
        assertTrue(report, "checked-out=1" in report)
        assertTrue(Files.exists(dir.resolve("events.log")))
        assertTrue(Files.exists(dir.resolve("snapshots/cart-web-1.snap")))
    }

    @Test
    fun `rule violations, bad input and usage errors map to exit codes`() {
        cli("open", "c1", "bob")
        val rejected = cli("checkout", "c1")
        assertEquals(1, rejected.code)
        assertTrue(rejected.err, "empty cart" in rejected.err)
        assertEquals(1, cli("add", "c1", "NOPE-1").code)
        assertEquals(1, cli("coupon", "c1", "FREE100").code)
        assertEquals(2, cli("add", "c1", "bad sku!").code)
        assertEquals(2, cli("frobnicate").code)
        assertEquals(2, cli().code)
        assertEquals(2, cli("qty", "c1", "MUG-001", "lots").code)
    }

    @Test
    fun `no-op commands say so`() {
        cli("open", "c1", "bob")
        cli("add", "c1", "MUG-001", "2")
        val r = cli("qty", "c1", "MUG-001", "2")
        assertEquals(0, r.code)
        assertTrue(r.out, "no change" in r.out)
    }

    @Test
    fun `demo runs end to end and verifies rebuilds`() {
        val r = cli("demo")
        assertEquals(0, r.code)
        assertTrue(r.out, "loaded from: snapshot@v4 + 2 event(s)" in r.out)
        assertTrue(r.out, "rebuild matches: yes" in r.out)
    }

    @Test
    fun `a corrupt log is reported with its own exit code`() {
        cli("open", "c1", "bob")
        cli("add", "c1", "MUG-001")
        val log = dir.resolve("events.log")
        val lines = Files.readAllLines(log)
        Files.write(log, listOf(lines[0].replace("bob", "eve")) + lines.drop(1))
        assertEquals(3, cli("show", "c1").code)
    }
}
