package jobscheduler

import jobscheduler.model.InvalidWorkloadException
import jobscheduler.model.RateLimit
import jobscheduler.spec.SpecException
import jobscheduler.spec.SpecParser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File

class SpecParserTest {

    @Test
    fun `parses resources, jobs, demands and comments`() {
        val w = SpecParser.parse(
            """
            # header comment
            resource api capacity=2 rate=3/10
            resource db  capacity=1 bucket=2/5   # trailing comment
            job fetch duration=4 uses=api
            job load  duration=3 uses=db,api:2 after=fetch priority=5
            """.trimIndent(),
        )
        assertEquals(RateLimit.SlidingWindow(3, 10), w.resources.getValue("api").rateLimit)
        assertEquals(RateLimit.TokenBucket(2, 5), w.resources.getValue("db").rateLimit)
        val load = w.job("load")
        assertEquals(3L, load.duration)
        assertEquals(mapOf("db" to 1, "api" to 2), load.demands)
        assertEquals(setOf("fetch"), load.dependsOn)
        assertEquals(5, load.priority)
    }

    @Test
    fun `syntax errors carry line numbers`() {
        expectSpecError("job a duration=1\njob b\n", line = 2, fragment = "needs duration")
        expectSpecError("resource r capacity=x", line = 1, fragment = "capacity must be an integer")
        expectSpecError("job a duration=1 colour=red", line = 1, fragment = "unknown key 'colour'")
        expectSpecError("\n\nwidget a", line = 3, fragment = "expected 'resource' or 'job'")
        expectSpecError("job a duration=0", line = 1, fragment = "duration must be positive")
        expectSpecError("resource r capacity=1 rate=1/2 bucket=1/2", line = 1, fragment = "either rate= or bucket=")
        expectSpecError("resource r capacity=1 rate=12", line = 1, fragment = "N/TICKS")
    }

    @Test
    fun `cross-reference errors are all reported together`() {
        try {
            SpecParser.parse("resource db capacity=1\njob a duration=1 uses=db:2,cache after=ghost\njob a duration=1")
            fail("expected InvalidWorkloadException")
        } catch (e: InvalidWorkloadException) {
            assertEquals(4, e.problems.size)
            assertTrue(e.problems.any { "duplicate job id 'a'" in it })
            assertTrue(e.problems.any { "unknown job 'ghost'" in it })
            assertTrue(e.problems.any { "unknown resource 'cache'" in it })
            assertTrue(e.problems.any { "needs 2 of 'db'" in it })
        }
    }

    @Test
    fun `bundled example parses`() {
        val w = SpecParser.parse(File("examples/etl.jobs").readText())
        assertEquals(12, w.jobs.size)
        assertEquals(3, w.resources.size)
    }

    private fun expectSpecError(text: String, line: Int, fragment: String) {
        try {
            SpecParser.parse(text)
            fail("expected SpecException for: $text")
        } catch (e: SpecException) {
            assertEquals(line, e.line)
            assertTrue("'${e.message}' should mention '$fragment'", fragment in e.message!!)
        }
    }
}
