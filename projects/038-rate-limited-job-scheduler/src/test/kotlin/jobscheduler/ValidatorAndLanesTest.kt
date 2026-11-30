package jobscheduler

import jobscheduler.engine.PriorityPolicy
import jobscheduler.engine.Schedule
import jobscheduler.engine.ScheduleValidator
import jobscheduler.engine.ScheduledJob
import jobscheduler.engine.Scheduler
import jobscheduler.lanes.IntervalPartitioner
import jobscheduler.model.RateLimit
import jobscheduler.model.Resource
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.random.Random

class ValidatorAndLanesTest {
    private val db = Resource("db", capacity = 1, rateLimit = RateLimit.SlidingWindow(1, 10))
    private val a = job("a", 3, uses = mapOf("db" to 1))
    private val b = job("b", 2, after = setOf("a"), uses = mapOf("db" to 1))
    private val w = workload(a, b, resources = listOf(db))

    private fun scheduleOf(vararg entries: ScheduledJob) = Schedule(entries.toList(), PriorityPolicy.FIFO)

    @Test
    fun `validator accepts a feasible schedule`() {
        assertEquals(emptyList<String>(), ScheduleValidator.violations(w, scheduleOf(ScheduledJob(a, 0), ScheduledJob(b, 10))))
    }

    @Test
    fun `validator reports dependency, capacity and rate violations`() {
        val problems = ScheduleValidator.violations(w, scheduleOf(ScheduledJob(a, 0), ScheduledJob(b, 1)))
        assertTrue(problems.any { "before dependency 'a'" in it })
        assertTrue(problems.any { "over capacity at tick 1" in it })
        assertTrue(problems.any { "rate limit" in it })
    }

    @Test
    fun `validator reports missing jobs`() {
        assertEquals(listOf("job 'b' was never scheduled"), ScheduleValidator.violations(w, scheduleOf(ScheduledJob(a, 0))))
    }

    @Test
    fun `lanes are reused once free and never exceed capacity`() {
        val pool = Resource("pool", 2)
        val s = scheduleOf(
            ScheduledJob(job("x", 4, uses = mapOf("pool" to 1)), 0),
            ScheduledJob(job("y", 2, uses = mapOf("pool" to 1)), 0),
            ScheduledJob(job("z", 3, uses = mapOf("pool" to 1)), 2),
        )
        val lanes = IntervalPartitioner.assign(s, pool.name, pool.capacity).associate { it.jobId to it.lanes }
        assertEquals(mapOf("x" to listOf(0), "y" to listOf(1), "z" to listOf(1)), lanes)
        assertEquals(2, IntervalPartitioner.peakUsage(s, "pool"))
    }

    @Test(expected = IllegalStateException::class)
    fun `overloaded resource cannot be partitioned`() {
        val s = scheduleOf(ScheduledJob(job("x", 2, uses = mapOf("p" to 1)), 0), ScheduledJob(job("y", 2, uses = mapOf("p" to 1)), 1))
        IntervalPartitioner.assign(s, "p", 1)
    }

    @Test
    fun `scheduler output always partitions into capacity lanes with no overlap`() {
        repeat(200) { seed ->
            val w = randomWorkload(Random(seed))
            val s = Scheduler().schedule(w)
            for (r in w.resources.values) {
                val perLane = IntervalPartitioner.assign(s, r.name, r.capacity)
                    .flatMap { la -> la.lanes.map { it to s[la.jobId] } }
                    .groupBy({ it.first }, { it.second })
                for ((lane, jobs) in perLane) {
                    assertTrue(lane in 0 until r.capacity)
                    jobs.sortedBy { it.start }.zipWithNext().forEach { (p, q) ->
                        assertTrue("seed $seed lane $lane", p.end <= q.start)
                    }
                }
                assertTrue(IntervalPartitioner.peakUsage(s, r.name) <= r.capacity)
            }
        }
    }
}
