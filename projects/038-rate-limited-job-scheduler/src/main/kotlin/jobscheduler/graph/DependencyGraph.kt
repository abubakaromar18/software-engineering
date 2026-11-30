package jobscheduler.graph

import jobscheduler.model.Job
import java.util.PriorityQueue

/** Thrown when dependencies form a cycle. [cycle] lists the ids around it, first == last. */
class CycleException(val cycle: List<String>) :
    IllegalArgumentException("dependency cycle: ${cycle.joinToString(" -> ")}")

/**
 * Directed acyclic graph of jobs, edges pointing from a prerequisite to its dependents.
 *
 * All traversals break ties by declaration order, so every result is deterministic. Callers are
 * expected to pass jobs whose dependencies all exist (see [jobscheduler.model.Workload]).
 */
class DependencyGraph(jobs: List<Job>) {
    private val jobs: List<Job> = jobs.toList()
    private val index: Map<String, Int> = this.jobs.withIndex().associate { (i, job) -> job.id to i }
    private val successors: List<List<Int>>
    private val predecessors: List<List<Int>>

    init {
        val succ = List(this.jobs.size) { mutableListOf<Int>() }
        val pred = List(this.jobs.size) { mutableListOf<Int>() }
        this.jobs.forEachIndexed { i, job ->
            for (dep in job.dependsOn) {
                val d = index[dep] ?: throw IllegalArgumentException("job '${job.id}' depends on unknown job '$dep'")
                succ[d] += i
                pred[i] += d
            }
        }
        successors = succ.map { it.sorted() }
        predecessors = pred.map { it.sorted() }
    }

    /** Ids of jobs that list [id] as a dependency, in declaration order. */
    fun dependentsOf(id: String): List<String> = successors[indexOf(id)].map { jobs[it].id }

    /**
     * Kahn's algorithm: repeatedly emit a job with no unfinished prerequisites. A min-heap on
     * declaration index (rather than a FIFO queue) makes the order stable and reproducible.
     * O((V + E) log V). Throws [CycleException] if some jobs can never become ready.
     */
    val topologicalOrder: List<Job> by lazy {
        val inDegree = IntArray(jobs.size) { predecessors[it].size }
        val ready = PriorityQueue<Int>()
        inDegree.forEachIndexed { i, d -> if (d == 0) ready += i }
        val order = ArrayList<Job>(jobs.size)
        while (ready.isNotEmpty()) {
            val i = ready.poll()
            order += jobs[i]
            for (s in successors[i]) if (--inDegree[s] == 0) ready += s
        }
        if (order.size < jobs.size) throw CycleException(findCycle(inDegree))
        order
    }

    /**
     * Upward rank of each job: its own duration plus the longest chain of work that must follow
     * it. This is the classic list-scheduling priority (HLFET); the maximum rank is the length of
     * the critical path, a lower bound on any schedule's makespan.
     */
    val ranks: Map<String, Long> by lazy {
        val rank = LongArray(jobs.size)
        for (job in topologicalOrder.asReversed()) {
            val i = index.getValue(job.id)
            rank[i] = job.duration + (successors[i].maxOfOrNull { rank[it] } ?: 0L)
        }
        jobs.indices.associate { jobs[it].id to rank[it] }
    }

    /** Length of the longest dependency chain, weighted by duration. */
    val criticalPathLength: Long by lazy { ranks.values.maxOrNull() ?: 0L }

    /** One longest chain of jobs, from a source to a sink. */
    val criticalPath: List<Job> by lazy {
        val path = mutableListOf<Job>()
        var current = jobs.indices
            .filter { predecessors[it].isEmpty() }
            .maxWithOrNull(compareBy<Int> { ranks.getValue(jobs[it].id) }.thenByDescending { it })
        while (current != null) {
            path += jobs[current]
            current = successors[current]
                .maxWithOrNull(compareBy<Int> { ranks.getValue(jobs[it].id) }.thenByDescending { it })
        }
        path
    }

    /** Position of each job in [topologicalOrder]; handy as a stable FIFO tie-breaker. */
    val topologicalIndex: Map<String, Int> by lazy {
        topologicalOrder.withIndex().associate { (i, job) -> job.id to i }
    }

    private fun indexOf(id: String) = index[id] ?: throw NoSuchElementException("no job '$id'")

    /**
     * Every job left with a positive in-degree after Kahn's algorithm either lies on a cycle or
     * is downstream of one, so it has a predecessor that is also left over. Walking backwards
     * along such predecessors must eventually revisit a node; the revisited stretch is a cycle.
     */
    private fun findCycle(inDegree: IntArray): List<String> {
        val stuck = jobs.indices.filter { inDegree[it] > 0 }.toSet()
        val seenAt = HashMap<Int, Int>()
        val walk = mutableListOf<Int>()
        var node = stuck.first()
        while (node !in seenAt) {
            seenAt[node] = walk.size
            walk += node
            node = predecessors[node].first { it in stuck }
        }
        // `walk` follows edges backwards; reverse it so the cycle reads in dependency order.
        val cycle = walk.subList(seenAt.getValue(node), walk.size).asReversed().map { jobs[it].id }
        return cycle + cycle.first()
    }
}
