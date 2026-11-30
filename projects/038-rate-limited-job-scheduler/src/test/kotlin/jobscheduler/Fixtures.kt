package jobscheduler

import jobscheduler.model.Job
import jobscheduler.model.RateLimit
import jobscheduler.model.Resource
import jobscheduler.model.Workload
import kotlin.random.Random

/** Compact builders so tests read like the scenario they describe. */
fun job(id: String, duration: Long = 1, after: Set<String> = emptySet(), uses: Map<String, Int> = emptyMap(), priority: Int = 0) =
    Job(id, duration, after, uses, priority)

fun workload(vararg jobs: Job, resources: List<Resource> = emptyList()) = Workload(jobs.toList(), resources)

/**
 * A random but always-valid workload: a DAG (edges only point to earlier jobs) over a few
 * resources, some of them rate limited. Seeded, so any failure is reproducible.
 */
fun randomWorkload(random: Random): Workload {
    val resources = (0 until random.nextInt(1, 4)).map { i ->
        val limit = when (random.nextInt(3)) {
            0 -> null
            1 -> RateLimit.SlidingWindow(random.nextInt(1, 4), random.nextLong(1, 8))
            else -> RateLimit.TokenBucket(random.nextInt(1, 4), random.nextLong(1, 6))
        }
        Resource("r$i", random.nextInt(1, 4), limit)
    }
    val jobs = (0 until random.nextInt(1, 25)).map { i ->
        val deps = (0 until i).filter { random.nextDouble() < 0.15 }.map { "j$it" }.toSet()
        val demands = resources.filter { random.nextDouble() < 0.4 }
            .associate { it.name to random.nextInt(1, it.capacity + 1) }
        Job("j$i", random.nextLong(1, 10), deps, demands, random.nextInt(0, 3))
    }
    return Workload(jobs, resources)
}
