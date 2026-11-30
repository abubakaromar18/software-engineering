package jobscheduler.engine

import jobscheduler.graph.DependencyGraph
import jobscheduler.model.Job

/**
 * Decides which ready job gets first claim on scarce resources (strategy pattern). Every policy
 * ends with the topological index so the order is total and runs are reproducible.
 */
enum class PriorityPolicy(val cliName: String) {
    /** Longest remaining chain first (HLFET). Usually the shortest makespan. */
    CRITICAL_PATH("critical-path") {
        override fun comparator(graph: DependencyGraph): Comparator<Job> =
            compareByDescending<Job> { graph.ranks.getValue(it.id) }
                .thenByDescending { it.priority }
                .then(fifo(graph))
    },

    /** User-assigned priority, highest first. */
    PRIORITY("priority") {
        override fun comparator(graph: DependencyGraph): Comparator<Job> =
            compareByDescending<Job> { it.priority }.then(fifo(graph))
    },

    /** Plain topological (declaration-stable) order. A baseline to compare the others against. */
    FIFO("fifo") {
        override fun comparator(graph: DependencyGraph): Comparator<Job> = fifo(graph)
    };

    abstract fun comparator(graph: DependencyGraph): Comparator<Job>

    companion object {
        fun fromCliName(name: String): PriorityPolicy =
            entries.firstOrNull { it.cliName == name }
                ?: throw IllegalArgumentException(
                    "unknown policy '$name' (expected one of ${entries.joinToString { it.cliName }})",
                )

        private fun fifo(graph: DependencyGraph): Comparator<Job> =
            compareBy { graph.topologicalIndex.getValue(it.id) }
    }
}
