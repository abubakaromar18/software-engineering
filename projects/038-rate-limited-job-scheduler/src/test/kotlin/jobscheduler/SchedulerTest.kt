package jobscheduler

import jobscheduler.engine.PriorityPolicy
import jobscheduler.engine.ScheduleValidator
import jobscheduler.engine.Scheduler
import jobscheduler.graph.CycleException
import jobscheduler.graph.DependencyGraph
import jobscheduler.model.RateLimit
import jobscheduler.model.Resource
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.random.Random

class SchedulerTest {

    @Test
    fun `a chain runs back to back`() {
        val s = Scheduler().schedule(workload(job("a", 2), job("b", 3, after = setOf("a")), job("c", 1, after = setOf("b"))))
        assertEquals(listOf(0L, 2L, 5L), listOf("a", "b", "c").map { s[it].start })
        assertEquals(6L, s.makespan)
    }

    @Test
    fun `without resources everything independent runs in parallel`() {
        val s = Scheduler().schedule(workload(job("a", 4), job("b", 2), job("c", 3, after = setOf("b"))))
        assertEquals(0L, s["a"].start)
        assertEquals(0L, s["b"].start)
        assertEquals(2L, s["c"].start)
        assertEquals(5L, s.makespan)
    }

    @Test
    fun `capacity serialises jobs and multi-unit demands block smaller ones`() {
        val pool = Resource("pool", capacity = 2)
        val s = Scheduler(PriorityPolicy.FIFO).schedule(
            workload(
                job("big", 3, uses = mapOf("pool" to 2)),
                job("small1", 2, uses = mapOf("pool" to 1)),
                job("small2", 2, uses = mapOf("pool" to 1)),
                resources = listOf(pool),
            ),
        )
        assertEquals(0L, s["big"].start)
        assertEquals(3L, s["small1"].start)
        assertEquals(3L, s["small2"].start)
    }

    @Test
    fun `rate limit spaces out starts even with spare capacity`() {
        val api = Resource("api", capacity = 10, rateLimit = RateLimit.SlidingWindow(maxStarts = 2, window = 5))
        val jobs = (1..5).map { job("call$it", 1, uses = mapOf("api" to 1)) }.toTypedArray()
        val s = Scheduler(PriorityPolicy.FIFO).schedule(workload(*jobs, resources = listOf(api)))
        assertEquals(listOf(0L, 0L, 5L, 5L, 10L), (1..5).map { s["call$it"].start })
    }

    @Test
    fun `token bucket burst then steady rate`() {
        val api = Resource("api", capacity = 10, rateLimit = RateLimit.TokenBucket(burst = 2, refillEvery = 3))
        val jobs = (1..4).map { job("call$it", 1, uses = mapOf("api" to 1)) }.toTypedArray()
        val s = Scheduler(PriorityPolicy.FIFO).schedule(workload(*jobs, resources = listOf(api)))
        assertEquals(listOf(0L, 0L, 3L, 6L), (1..4).map { s["call$it"].start })
    }

    @Test
    fun `a job needing a throttled and a free resource waits for the throttle`() {
        val resources = listOf(Resource("api", 5, RateLimit.SlidingWindow(1, 4)), Resource("cpu", 5))
        val s = Scheduler(PriorityPolicy.FIFO).schedule(
            workload(job("x", 1, uses = mapOf("api" to 1)), job("y", 1, uses = mapOf("api" to 1, "cpu" to 1)), resources = resources),
        )
        assertEquals(4L, s["y"].start)
    }

    @Test
    fun `critical path policy beats fifo when a long chain hides behind short jobs`() {
        // One worker. FIFO runs the two short jobs first and the long chain finishes late;
        // critical-path ordering starts the chain head immediately and overlaps the rest.
        val worker = Resource("worker", 1)
        val w = workload(
            job("short1", 2, uses = mapOf("worker" to 1)),
            job("short2", 2, uses = mapOf("worker" to 1)),
            job("head", 1, uses = mapOf("worker" to 1)),
            job("tail", 6, after = setOf("head")),
            resources = listOf(worker),
        )
        val fifo = Scheduler(PriorityPolicy.FIFO).schedule(w).makespan
        val cp = Scheduler(PriorityPolicy.CRITICAL_PATH).schedule(w).makespan
        assertEquals(11L, fifo)
        assertEquals(7L, cp)
        assertEquals(cp, DependencyGraph(w.jobs).criticalPathLength)
    }

    @Test
    fun `priority policy honours user priority`() {
        val worker = Resource("worker", 1)
        val s = Scheduler(PriorityPolicy.PRIORITY).schedule(
            workload(job("low", 1, uses = mapOf("worker" to 1)), job("high", 1, uses = mapOf("worker" to 1), priority = 9), resources = listOf(worker)),
        )
        assertEquals(0L, s["high"].start)
        assertEquals(1L, s["low"].start)
    }

    @Test(expected = CycleException::class)
    fun `cycles are rejected before scheduling`() {
        Scheduler().schedule(workload(job("a", after = setOf("b")), job("b", after = setOf("a"))))
    }

    @Test
    fun `random workloads always produce feasible schedules no shorter than the critical path`() {
        repeat(300) { seed ->
            val w = randomWorkload(Random(seed))
            val bound = DependencyGraph(w.jobs).criticalPathLength
            for (policy in PriorityPolicy.entries) {
                val s = Scheduler(policy).schedule(w)
                assertEquals("seed $seed $policy", emptyList<String>(), ScheduleValidator.violations(w, s))
                assertTrue("seed $seed $policy", s.makespan >= bound)
            }
        }
    }

    @Test
    fun `scheduling is deterministic`() {
        val w = randomWorkload(Random(42))
        val first = Scheduler().schedule(w).entries
        repeat(5) { assertEquals(first, Scheduler().schedule(w).entries) }
    }
}
