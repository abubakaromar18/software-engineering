package jobscheduler

import jobscheduler.graph.CycleException
import jobscheduler.graph.DependencyGraph
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import kotlin.random.Random

class DependencyGraphTest {

    @Test
    fun `topological order puts every job after its dependencies`() {
        repeat(100) { seed ->
            val jobs = randomWorkload(Random(seed)).jobs.shuffled(Random(seed))
            val position = DependencyGraph(jobs).topologicalOrder.withIndex().associate { (i, j) -> j.id to i }
            assertEquals(jobs.size, position.size)
            for (job in jobs) for (dep in job.dependsOn) {
                assertTrue("$dep before ${job.id}", position.getValue(dep) < position.getValue(job.id))
            }
        }
    }

    @Test
    fun `ties are broken by declaration order`() {
        val graph = DependencyGraph(listOf(job("c"), job("a"), job("b", after = setOf("c")), job("d")))
        assertEquals(listOf("c", "a", "b", "d"), graph.topologicalOrder.map { it.id })
    }

    @Test
    fun `cycle is reported in dependency order`() {
        val jobs = listOf(
            job("start"),
            job("build", after = setOf("start", "package")),
            job("test", after = setOf("build")),
            job("package", after = setOf("test")),
            job("deploy", after = setOf("package")),
        )
        try {
            DependencyGraph(jobs).topologicalOrder
            fail("expected a cycle")
        } catch (e: CycleException) {
            assertEquals(e.cycle.first(), e.cycle.last())
            assertEquals(setOf("build", "test", "package"), e.cycle.toSet())
            // Each consecutive pair must be a real edge: the later job depends on the earlier one.
            val byId = jobs.associateBy { it.id }
            e.cycle.zipWithNext().forEach { (from, to) -> assertTrue("$to after $from", from in byId.getValue(to).dependsOn) }
        }
    }

    @Test
    fun `ranks and critical path follow the longest weighted chain`() {
        val graph = DependencyGraph(
            listOf(
                job("a", 2), job("b", 5, after = setOf("a")), job("c", 1, after = setOf("a")),
                job("d", 3, after = setOf("b", "c")), job("lonely", 4),
            ),
        )
        assertEquals(mapOf("a" to 10L, "b" to 8L, "c" to 4L, "d" to 3L, "lonely" to 4L), graph.ranks)
        assertEquals(10L, graph.criticalPathLength)
        assertEquals(listOf("a", "b", "d"), graph.criticalPath.map { it.id })
        assertEquals(listOf("b", "c"), graph.dependentsOf("a"))
    }

    @Test(expected = IllegalArgumentException::class)
    fun `unknown dependency is rejected`() {
        DependencyGraph(listOf(job("a", after = setOf("ghost"))))
    }
}
