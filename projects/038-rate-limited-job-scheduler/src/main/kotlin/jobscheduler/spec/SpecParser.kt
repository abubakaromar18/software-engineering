package jobscheduler.spec

import jobscheduler.model.Job
import jobscheduler.model.RateLimit
import jobscheduler.model.Resource
import jobscheduler.model.Workload

/** A syntax or value error in a spec file, pinned to its 1-based line number. */
class SpecException(val line: Int, message: String) : IllegalArgumentException("line $line: $message")

/**
 * Parses the line-oriented workload format:
 *
 * ```
 * # comment
 * resource api    capacity=2 rate=3/10      # at most 3 starts in any 10 ticks
 * resource db     capacity=1 bucket=2/5     # burst of 2, one more every 5 ticks
 * job fetch duration=4 uses=api
 * job load  duration=3 uses=db,worker:2 after=fetch priority=5
 * ```
 *
 * Kept deliberately dependency-free; a real service would accept JSON/YAML behind the same model.
 */
object SpecParser {
    private val RESOURCE_KEYS = setOf("capacity", "rate", "bucket")
    private val JOB_KEYS = setOf("duration", "uses", "after", "priority")
    private val NAME = Regex("[A-Za-z0-9_.-]+")

    fun parse(text: String): Workload {
        val jobs = mutableListOf<Job>()
        val resources = mutableListOf<Resource>()
        text.lineSequence().forEachIndexed { i, raw ->
            val line = raw.substringBefore('#').trim()
            if (line.isEmpty()) return@forEachIndexed
            val lineNo = i + 1
            val tokens = line.split(Regex("\\s+"))
            try {
                when (tokens[0]) {
                    "resource" -> resources += parseResource(tokens, lineNo)
                    "job" -> jobs += parseJob(tokens, lineNo)
                    else -> throw SpecException(lineNo, "expected 'resource' or 'job', found '${tokens[0]}'")
                }
            } catch (e: SpecException) {
                throw e
            } catch (e: IllegalArgumentException) {
                // Model invariants (e.g. non-positive duration) are reported with their line number.
                throw SpecException(lineNo, e.message ?: "invalid value")
            }
        }
        return Workload(jobs, resources)
    }

    private fun parseResource(tokens: List<String>, line: Int): Resource {
        val name = name(tokens, line, "resource")
        val attrs = attributes(tokens.drop(2), RESOURCE_KEYS, line)
        val capacity = attrs["capacity"]?.let { int(it, "capacity", line) }
            ?: throw SpecException(line, "resource '$name' needs capacity=N")
        val rate = attrs["rate"]?.let { ratio(it, "rate", line) }
            ?.let { (n, w) -> RateLimit.SlidingWindow(n.toInt(), w) }
        val bucket = attrs["bucket"]?.let { ratio(it, "bucket", line) }
            ?.let { (b, p) -> RateLimit.TokenBucket(b.toInt(), p) }
        if (rate != null && bucket != null) throw SpecException(line, "use either rate= or bucket=, not both")
        return Resource(name, capacity, rate ?: bucket)
    }

    private fun parseJob(tokens: List<String>, line: Int): Job {
        val id = name(tokens, line, "job")
        val attrs = attributes(tokens.drop(2), JOB_KEYS, line)
        val duration = attrs["duration"]?.let { long(it, "duration", line) }
            ?: throw SpecException(line, "job '$id' needs duration=N")
        val demands = list(attrs["uses"]).associate { item ->
            val resource = item.substringBefore(':')
            val units = if (':' in item) int(item.substringAfter(':'), "units of '$resource'", line) else 1
            checkName(resource, line)
            resource to units
        }
        val after = list(attrs["after"]).onEach { checkName(it, line) }.toSet()
        val priority = attrs["priority"]?.let { int(it, "priority", line) } ?: 0
        return Job(id, duration, after, demands, priority)
    }

    private fun name(tokens: List<String>, line: Int, kind: String): String =
        tokens.getOrNull(1)?.takeUnless { '=' in it }?.also { checkName(it, line) }
            ?: throw SpecException(line, "$kind needs a name")

    private fun checkName(name: String, line: Int) {
        if (!NAME.matches(name)) throw SpecException(line, "invalid name '$name'")
    }

    private fun attributes(tokens: List<String>, allowed: Set<String>, line: Int): Map<String, String> {
        val attrs = LinkedHashMap<String, String>()
        for (token in tokens) {
            val key = token.substringBefore('=', missingDelimiterValue = "")
            if (key.isEmpty()) throw SpecException(line, "expected key=value, found '$token'")
            if (key !in allowed) throw SpecException(line, "unknown key '$key' (allowed: ${allowed.joinToString()})")
            if (attrs.put(key, token.substringAfter('=')) != null) throw SpecException(line, "duplicate key '$key'")
        }
        return attrs
    }

    private fun list(value: String?): List<String> =
        value?.split(',')?.map { it.trim() }?.filter { it.isNotEmpty() } ?: emptyList()

    private fun long(value: String, what: String, line: Int): Long =
        value.toLongOrNull() ?: throw SpecException(line, "$what must be an integer, found '$value'")

    private fun int(value: String, what: String, line: Int): Int =
        value.toIntOrNull() ?: throw SpecException(line, "$what must be an integer, found '$value'")

    private fun ratio(value: String, what: String, line: Int): Pair<Long, Long> {
        val parts = value.split('/')
        if (parts.size != 2) throw SpecException(line, "$what must look like N/TICKS, found '$value'")
        return long(parts[0], what, line) to long(parts[1], what, line)
    }
}
