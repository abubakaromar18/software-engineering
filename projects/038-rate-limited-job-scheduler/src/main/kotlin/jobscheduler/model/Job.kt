package jobscheduler.model

/**
 * A unit of work. Time is logical: [duration] is measured in abstract ticks so schedules are
 * deterministic and testable without a wall clock.
 *
 * @property dependsOn ids of jobs that must *finish* before this job may start.
 * @property demands resource name to number of units held for the whole run of the job.
 * @property priority tie-breaker for policies that use it; higher runs first.
 */
data class Job(
    val id: String,
    val duration: Long,
    val dependsOn: Set<String> = emptySet(),
    val demands: Map<String, Int> = emptyMap(),
    val priority: Int = 0,
) {
    init {
        require(id.isNotBlank()) { "job id must not be blank" }
        require(duration > 0) { "job '$id': duration must be positive, was $duration" }
        require(id !in dependsOn) { "job '$id' depends on itself" }
        demands.forEach { (resource, units) ->
            require(units > 0) { "job '$id': demand for '$resource' must be positive, was $units" }
        }
    }
}
