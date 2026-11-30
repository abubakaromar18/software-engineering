package jobscheduler.engine

import jobscheduler.model.Job

/** A job placed on the timeline. It holds its resources over the half-open interval [start, end). */
data class ScheduledJob(val job: Job, val start: Long) {
    val end: Long get() = start + job.duration
}

/** Output of the scheduler, ordered by start time (ties by job id). */
class Schedule(entries: List<ScheduledJob>, val policy: PriorityPolicy) {
    val entries: List<ScheduledJob> = entries.sortedWith(compareBy({ it.start }, { it.job.id }))

    private val byId = this.entries.associateBy { it.job.id }

    /** Time at which the last job finishes. */
    val makespan: Long get() = entries.maxOfOrNull { it.end } ?: 0L

    operator fun get(jobId: String): ScheduledJob =
        byId[jobId] ?: throw NoSuchElementException("job '$jobId' is not in the schedule")
}
