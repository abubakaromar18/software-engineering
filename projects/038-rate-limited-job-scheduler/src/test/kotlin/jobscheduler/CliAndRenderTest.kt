package jobscheduler

import jobscheduler.engine.Scheduler
import jobscheduler.render.GanttRenderer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.io.PrintStream

class CliAndRenderTest {

    @Test
    fun `gantt chart draws one bar per job`() {
        val s = Scheduler().schedule(workload(job("a", 2), job("bb", 3, after = setOf("a"))))
        val expected = """
            time: 1 column = 1 tick(s), makespan = 5
            a  |##...| 0-2
            bb |..###| 2-5
        """.trimIndent() + "\n"
        assertEquals(expected, GanttRenderer(width = 10).render(s))
    }

    @Test
    fun `gantt chart scales long schedules`() {
        val s = Scheduler().schedule(workload(job("a", 100), job("b", 100, after = setOf("a"))))
        val lines = GanttRenderer(width = 20).render(s).lines()
        assertTrue(lines[0].startsWith("time: 1 column = 10 tick(s)"))
        assertEquals("a |##########..........| 0-100", lines[1])
    }

    @Test
    fun `schedule command prints summary and chart for the example`() {
        val (code, out, _) = run("schedule", "examples/etl.jobs", "--width", "40")
        assertEquals(0, code)
        assertTrue(out, out.contains("policy: critical-path, jobs: 12"))
        assertTrue(out, out.contains("makespan:"))
        assertTrue(out, out.contains("warehouse: peak 1/1"))
        assertTrue(out, out.contains("partner-api#"))
    }

    @Test
    fun `compare lists every policy`() {
        val (code, out, _) = run("compare", "examples/etl.jobs")
        assertEquals(0, code)
        listOf("critical-path", "priority", "fifo").forEach { assertTrue(out, it in out) }
    }

    @Test
    fun `cycle in spec exits with code 1 and names the cycle`() {
        val (code, _, err) = run("order", "examples/cycle.jobs")
        assertEquals(1, code)
        assertTrue(err, "dependency cycle" in err)
    }

    @Test
    fun `bad usage exits with code 2`() {
        assertEquals(2, run("schedule").first)
        assertEquals(2, run("schedule", "examples/etl.jobs", "--bogus").first)
        assertEquals(1, run("schedule", "examples/etl.jobs", "--policy", "random").first)
        assertEquals(1, run("schedule", "does/not/exist.jobs").first)
    }

    private fun run(vararg args: String): Triple<Int, String, String> {
        val out = ByteArrayOutputStream()
        val err = ByteArrayOutputStream()
        val code = Cli(PrintStream(out), PrintStream(err)).run(arrayOf(*args))
        return Triple(code, out.toString(), err.toString())
    }
}
