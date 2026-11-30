package jobscheduler.engine

import jobscheduler.graph.DependencyGraph
import jobscheduler.limit.StartLimiter
import jobscheduler.model.Job
import jobscheduler.model.Workload
import java.util.PriorityQueue

/**
 * Event-driven list scheduler.
 *
 * Time jumps between "interesting" ticks only: a running job finishing (frees capacity and may
 * make dependents ready) or a rate limiter reopening. At each tick, ready jobs are offered
 * resources in [policy] order; a job starts only if *every* resource it needs has spare capacity
 * and a free start slot. Lower-priority jobs may start while a higher-priority one is blocked
 * (greedy backfilling), which keeps resources busy but can delay large jobs.
 *
 * Cost: O(T · R · log R) where T is the number of distinct event ticks and R the ready-queue size.
 */
class Scheduler(private val policy: PriorityPolicy = PriorityPolicy.CRITICAL_PATH) {

    fun schedule(workload: Workload): Schedule = Run(workload).execute()

    /** All mutable state of one scheduling run, so a [Scheduler] itself stays reusable and thread-safe. */
    private inner class Run(private val workload: Workload) {
        private val graph = DependencyGraph(workload.jobs).also { it.topologicalOrder } // fail fast on cycles
        private val ready = PriorityQueue(policy.comparator(graph))
        private val running = PriorityQueue(compareBy<ScheduledJob>({ it.end }, { it.job.id }))
        private val unmetDependencies = workload.jobs.associateTo(HashMap()) { it.id to it.dependsOn.size }
        private val inUse = HashMap<String, Int>()
        private val limiters: Map<String, StartLimiter> = workload.resources.values
            .mapNotNull { r -> r.rateLimit?.let { r.name to it.newLimiter() } }
            .toMap()
        private val placed = ArrayList<ScheduledJob>(workload.jobs.size)

        fun execute(): Schedule {
            workload.jobs.filter { it.dependsOn.isEmpty() }.forEach(ready::add)
            var now = 0L
            while (placed.size < workload.jobs.size) {
                completeJobsFinishedBy(now)
                val limiterWakeUp = startWhatFits(now)
                if (placed.size == workload.jobs.size) break
                val next = minOf(running.peek()?.end ?: Long.MAX_VALUE, limiterWakeUp)
                // Unreachable for a validated workload: something is always running or throttled.
                check(next != Long.MAX_VALUE && next > now) { "scheduler stalled at tick $now" }
                now = next
            }
            return Schedule(placed, policy)
        }

        private fun completeJobsFinishedBy(now: Long) {
            while (running.peek()?.let { it.end <= now } == true) {
                val done = running.poll()
                done.job.demands.forEach { (r, units) -> inUse.merge(r, -units, Int::plus) }
                for (dependent in graph.dependentsOf(done.job.id)) {
                    val left = unmetDependencies.merge(dependent, -1, Int::plus)
                    if (left == 0) ready += workload.job(dependent)
                }
            }
        }

        /** Starts every ready job that fits right now; returns the earliest limiter reopening, if any. */
        private fun startWhatFits(now: Long): Long {
            var wakeUp = Long.MAX_VALUE
            val deferred = ArrayList<Job>()
            while (ready.isNotEmpty()) {
                val job = ready.poll()
                when (val verdict = admission(job, now)) {
                    Admission.Start -> start(job, now)
                    Admission.WaitForCapacity -> deferred += job
                    is Admission.WaitUntil -> {
                        deferred += job
                        wakeUp = minOf(wakeUp, verdict.tick)
                    }
                }
            }
            ready.addAll(deferred)
            return wakeUp
        }

        private fun admission(job: Job, now: Long): Admission {
            var throttledUntil = now
            for ((r, units) in job.demands) {
                val capacity = workload.resources.getValue(r).capacity
                if (inUse.getOrDefault(r, 0) + units > capacity) return Admission.WaitForCapacity
                limiters[r]?.let { throttledUntil = maxOf(throttledUntil, it.earliestAllowed(now)) }
            }
            return if (throttledUntil == now) Admission.Start else Admission.WaitUntil(throttledUntil)
        }

        private fun start(job: Job, now: Long) {
            job.demands.forEach { (r, units) ->
                inUse.merge(r, units, Int::plus)
                limiters[r]?.record(now)
            }
            ScheduledJob(job, now).also { running += it; placed += it }
        }
    }

    private sealed interface Admission {
        data object Start : Admission
        data object WaitForCapacity : Admission
        data class WaitUntil(val tick: Long) : Admission
    }
}
