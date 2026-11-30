package jobscheduler

import jobscheduler.engine.PriorityPolicy
import jobscheduler.engine.Schedule
import jobscheduler.engine.ScheduleValidator
import jobscheduler.engine.Scheduler
import jobscheduler.graph.DependencyGraph
import jobscheduler.lanes.IntervalPartitioner
import jobscheduler.model.Workload
import jobscheduler.render.GanttRenderer
import jobscheduler.spec.SpecParser
import java.io.File
import java.io.IOException
import java.io.PrintStream
import kotlin.system.exitProcess

private const val USAGE = """usage:
  jobscheduler schedule <spec> [--policy critical-path|priority|fifo] [--width N]
  jobscheduler compare  <spec>     makespan under every policy
  jobscheduler order    <spec>     topological order and critical path"""

/** Raised for malformed command lines; reported together with the usage text. */
class UsageException(message: String) : IllegalArgumentException(message)

fun main(args: Array<String>) {
    exitProcess(Cli(System.out, System.err).run(args))
}

/** Command-line front end. Output streams are injected so tests can capture them. */
class Cli(private val out: PrintStream, private val err: PrintStream) {

    /** Runs one command and returns the process exit code (0 ok, 1 bad input, 2 bad usage). */
    fun run(args: Array<String>): Int = try {
        val command = args.firstOrNull() ?: throw UsageException("missing command")
        if (command in setOf("help", "--help", "-h")) {
            out.println(USAGE)
        } else {
            val options = Options.parse(args.drop(1))
            val workload = load(options.specPath)
            when (command) {
                "schedule" -> schedule(workload, options)
                "compare" -> compare(workload)
                "order" -> order(workload)
                else -> throw UsageException("unknown command '$command'")
            }
        }
        0
    } catch (e: UsageException) {
        err.println("error: ${e.message}\n$USAGE")
        2
    } catch (e: IllegalArgumentException) {
        err.println("error: ${e.message}")
        1
    } catch (e: IOException) {
        err.println("error: ${e.message}")
        1
    }

    private fun load(path: String): Workload {
        val file = File(path)
        if (!file.isFile) throw IOException("cannot read spec file '$path'")
        return SpecParser.parse(file.readText())
    }

    private fun schedule(workload: Workload, options: Options) {
        val schedule = Scheduler(options.policy).schedule(workload)
        val violations = ScheduleValidator.violations(workload, schedule)
        check(violations.isEmpty()) { "internal error, infeasible schedule:\n" + violations.joinToString("\n") }

        val graph = DependencyGraph(workload.jobs)
        val lanes = workload.resources.values.associate { r ->
            r.name to IntervalPartitioner.assign(schedule, r.name, r.capacity)
        }
        out.println("policy: ${options.policy.cliName}, jobs: ${workload.jobs.size}")
        out.println("critical path: ${graph.criticalPathLength} ticks (${graph.criticalPath.joinToString(" -> ") { it.id }})")
        out.println("makespan: ${schedule.makespan} ticks")
        for (r in workload.resources.values.sortedBy { it.name }) {
            val limit = r.rateLimit?.let { ", limit $it" } ?: ""
            out.println("  ${r.name}: peak ${IntervalPartitioner.peakUsage(schedule, r.name)}/${r.capacity}$limit")
        }
        out.println()
        out.print(GanttRenderer(options.width).render(schedule, lanes))
    }

    private fun compare(workload: Workload) {
        val bound = DependencyGraph(workload.jobs).criticalPathLength
        out.println("lower bound (critical path): $bound")
        for (policy in PriorityPolicy.entries) {
            val schedule: Schedule = Scheduler(policy).schedule(workload)
            out.println("${policy.cliName.padEnd(14)} makespan ${schedule.makespan}")
        }
    }

    private fun order(workload: Workload) {
        val graph = DependencyGraph(workload.jobs)
        out.println("topological order: ${graph.topologicalOrder.joinToString(" ") { it.id }}")
        out.println("critical path (${graph.criticalPathLength}): ${graph.criticalPath.joinToString(" -> ") { it.id }}")
    }

    private data class Options(val specPath: String, val policy: PriorityPolicy, val width: Int) {
        companion object {
            fun parse(args: List<String>): Options {
                var policy = PriorityPolicy.CRITICAL_PATH
                var width = 60
                val positional = mutableListOf<String>()
                val it = args.iterator()
                while (it.hasNext()) {
                    when (val arg = it.next()) {
                        "--policy" -> policy = PriorityPolicy.fromCliName(value(it, arg))
                        "--width" -> width = value(it, arg).toIntOrNull()
                            ?: throw UsageException("--width needs an integer")
                        else -> if (arg.startsWith("--")) throw UsageException("unknown option '$arg'") else positional += arg
                    }
                }
                val spec = positional.singleOrNull() ?: throw UsageException("expected exactly one spec file")
                return Options(spec, policy, width)
            }

            private fun value(it: Iterator<String>, flag: String): String =
                if (it.hasNext()) it.next() else throw UsageException("$flag needs a value")
        }
    }
}
