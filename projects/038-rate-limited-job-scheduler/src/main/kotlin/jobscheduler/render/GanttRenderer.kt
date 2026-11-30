package jobscheduler.render

import jobscheduler.engine.Schedule
import jobscheduler.lanes.LaneAssignment
import kotlin.math.ceil

/**
 * Renders a schedule as an ASCII Gantt chart, one row per job:
 *
 * ```
 * fetch   |####......| 0-4    api#0
 * ```
 *
 * Time is scaled so the chart fits in [width] columns; each column covers `ceil(makespan/width)`
 * ticks, so a job is drawn over every column its interval touches.
 */
class GanttRenderer(private val width: Int = 60) {
    init {
        require(width >= 10) { "chart width must be at least 10 columns" }
    }

    fun render(schedule: Schedule, lanes: Map<String, List<LaneAssignment>> = emptyMap()): String {
        if (schedule.entries.isEmpty()) return "(empty schedule)\n"
        val makespan = schedule.makespan
        val ticksPerColumn = maxOf(1L, ceil(makespan.toDouble() / width).toLong())
        val columns = ceil(makespan.toDouble() / ticksPerColumn).toInt()
        val idWidth = schedule.entries.maxOf { it.job.id.length }
        val spanWidth = schedule.entries.maxOf { "${it.start}-${it.end}".length }
        val lanesByJob = lanes.flatMap { (resource, assignments) ->
            assignments.map { it.jobId to it.lanes.joinToString(",") { lane -> "$resource#$lane" } }
        }.groupBy({ it.first }, { it.second })

        return buildString {
            appendLine("time: 1 column = $ticksPerColumn tick(s), makespan = $makespan")
            for (entry in schedule.entries) {
                val first = (entry.start / ticksPerColumn).toInt()
                val last = ((entry.end - 1) / ticksPerColumn).toInt()
                val bar = CharArray(columns) { if (it in first..last) '#' else '.' }
                val held = lanesByJob[entry.job.id].orEmpty().sorted().joinToString(" ")
                val row = "${entry.job.id.padEnd(idWidth)} |${String(bar)}| " +
                    "${"${entry.start}-${entry.end}".padEnd(spanWidth)}  $held"
                appendLine(row.trimEnd())
            }
        }
    }
}
