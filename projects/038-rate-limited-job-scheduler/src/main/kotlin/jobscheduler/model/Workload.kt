package jobscheduler.model

/** Thrown when a workload is internally inconsistent. Lists every problem, not just the first. */
class InvalidWorkloadException(val problems: List<String>) :
    IllegalArgumentException("invalid workload:\n" + problems.joinToString("\n") { "  - $it" })

/**
 * The complete input to the scheduler: jobs plus the resources they draw on.
 * Construction validates cross-references so that later stages can assume a consistent model.
 */
class Workload(jobs: List<Job>, resources: List<Resource>) {
    val jobs: List<Job> = jobs.toList()
    val resources: Map<String, Resource> = resources.associateBy { it.name }

    private val jobsById: Map<String, Job> = this.jobs.associateBy { it.id }

    init {
        val problems = buildList {
            duplicates(jobs.map { it.id }).forEach { add("duplicate job id '$it'") }
            duplicates(resources.map { it.name }).forEach { add("duplicate resource '$it'") }
            for (job in jobs) {
                job.dependsOn.filterNot { it in jobsById }.sorted().forEach {
                    add("job '${job.id}' depends on unknown job '$it'")
                }
                for ((name, units) in job.demands.toSortedMap()) {
                    val resource = this@Workload.resources[name]
                    when {
                        resource == null -> add("job '${job.id}' uses unknown resource '$name'")
                        units > resource.capacity -> add(
                            "job '${job.id}' needs $units of '$name' but its capacity is ${resource.capacity}",
                        )
                    }
                }
            }
        }
        if (problems.isNotEmpty()) throw InvalidWorkloadException(problems)
    }

    fun job(id: String): Job = jobsById[id] ?: throw NoSuchElementException("no job '$id'")

    private fun duplicates(names: List<String>): List<String> =
        names.groupingBy { it }.eachCount().filterValues { it > 1 }.keys.sorted()
}
