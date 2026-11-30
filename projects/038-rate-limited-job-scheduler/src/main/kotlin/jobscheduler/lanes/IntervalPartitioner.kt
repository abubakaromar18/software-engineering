package jobscheduler.lanes

import jobscheduler.engine.Schedule
import jobscheduler.engine.ScheduledJob
import java.util.PriorityQueue

/** A job's claim on concrete numbered slots ("lanes") of one resource, e.g. connections #0 and #2. */
data class LaneAssignment(val jobId: String, val lanes: List<Int>)

/**
 * Interval partitioning: turns "this job holds 2 units of `db` from t=3 to t=8" into "it holds
 * connections #0 and #1". Processing intervals by start time and always reusing the
 * lowest-numbered free lane needs exactly as many lanes as the peak overlap, which is the
 * classic greedy optimum. It doubles as a constructive proof that capacity is never exceeded.
 */
object IntervalPartitioner {

    /** Assigns lanes `0 until capacity` for [resource]; throws if the schedule overloads it. */
    fun assign(schedule: Schedule, resource: String, capacity: Int): List<LaneAssignment> {
        val free = PriorityQueue<Int>((0 until capacity).toList())
        // (end tick, lane) for lanes currently held, earliest release first.
        val busy = PriorityQueue(compareBy<Pair<Long, Int>>({ it.first }, { it.second }))
        return users(schedule, resource).map { entry ->
            while (busy.peek()?.let { it.first <= entry.start } == true) free += busy.poll().second
            val units = entry.job.demands.getValue(resource)
            check(free.size >= units) {
                "'$resource' needs $units lane(s) for '${entry.job.id}' at tick ${entry.start} but only ${free.size} are free"
            }
            val lanes = List(units) { free.poll() }
            lanes.forEach { busy += entry.end to it }
            LaneAssignment(entry.job.id, lanes)
        }
    }

    /** Maximum number of units of [resource] held at any instant (the interval graph's clique size). */
    fun peakUsage(schedule: Schedule, resource: String): Int {
        val events = users(schedule, resource).flatMap { e ->
            val units = e.job.demands.getValue(resource)
            listOf(e.start to units, e.end to -units)
        }.sortedWith(compareBy({ it.first }, { it.second }))
        var level = 0
        var peak = 0
        for ((_, delta) in events) {
            level += delta
            peak = maxOf(peak, level)
        }
        return peak
    }

    private fun users(schedule: Schedule, resource: String): List<ScheduledJob> =
        schedule.entries.filter { resource in it.job.demands }
}
