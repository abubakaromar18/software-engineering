package jobscheduler.engine

import jobscheduler.model.Workload

/**
 * Independent checker for a schedule: it re-derives every constraint from the workload instead of
 * trusting scheduler internals. Used by property tests and by the CLI as a self-check.
 */
object ScheduleValidator {

    /** Returns human-readable violations; an empty list means the schedule is feasible. */
    fun violations(workload: Workload, schedule: Schedule): List<String> = buildList {
        val placedIds = schedule.entries.map { it.job.id }
        val expected = workload.jobs.map { it.id }.toSet()
        (expected - placedIds.toSet()).sorted().forEach { add("job '$it' was never scheduled") }
        placedIds.groupingBy { it }.eachCount().filterValues { it > 1 }.keys.sorted()
            .forEach { add("job '$it' was scheduled more than once") }
        if (isNotEmpty()) return@buildList

        for (entry in schedule.entries) {
            if (entry.start < 0) add("job '${entry.job.id}' starts before tick 0")
            for (dep in entry.job.dependsOn.sorted()) {
                val depEnd = schedule[dep].end
                if (entry.start < depEnd) {
                    add("job '${entry.job.id}' starts at ${entry.start} before dependency '$dep' ends at $depEnd")
                }
            }
        }
        for (resource in workload.resources.values.sortedBy { it.name }) {
            val users = schedule.entries.filter { resource.name in it.job.demands }
            checkCapacity(resource.name, resource.capacity, users)
            resource.rateLimit?.let { limit ->
                val limiter = limit.newLimiter()
                for (start in users.map { it.start }.sorted()) {
                    if (limiter.earliestAllowed(start) != start) {
                        add("'${resource.name}' rate limit ($limit) exceeded at tick $start")
                        return@let
                    }
                    limiter.record(start)
                }
            }
        }
    }

    /** Sweep line over start/end events; ends sort before starts at the same tick (half-open intervals). */
    private fun MutableList<String>.checkCapacity(name: String, capacity: Int, users: List<ScheduledJob>) {
        val events = users.flatMap { e ->
            val units = e.job.demands.getValue(name)
            listOf(e.start to units, e.end to -units)
        }.sortedWith(compareBy({ it.first }, { it.second }))
        var level = 0
        for ((tick, delta) in events) {
            level += delta
            if (level > capacity) {
                add("'$name' over capacity at tick $tick: $level > $capacity")
                return
            }
        }
    }
}
