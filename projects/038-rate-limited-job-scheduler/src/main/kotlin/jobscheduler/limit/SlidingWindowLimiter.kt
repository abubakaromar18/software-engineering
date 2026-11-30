package jobscheduler.limit

/**
 * Sliding-window log: remembers the last [maxStarts] start times and allows a new start only if
 * fewer than [maxStarts] of them fall in the window `(now - window, now]`.
 *
 * Exact (no boundary bursts like a fixed window counter) at the cost of O(maxStarts) memory.
 */
class SlidingWindowLimiter(private val maxStarts: Int, private val window: Long) : StartLimiter {
    private val starts = ArrayDeque<Long>()
    private var lastSeen = Long.MIN_VALUE

    init {
        require(maxStarts > 0 && window > 0) { "maxStarts and window must be positive" }
    }

    override fun earliestAllowed(now: Long): Long {
        advance(now)
        return if (starts.size < maxStarts) now else starts.first() + window
    }

    override fun record(at: Long) {
        check(earliestAllowed(at) == at) { "rate limit exceeded at tick $at" }
        starts.addLast(at)
    }

    private fun advance(now: Long) {
        require(now >= lastSeen) { "time went backwards: $now < $lastSeen" }
        lastSeen = now
        while (starts.isNotEmpty() && starts.first() <= now - window) starts.removeFirst()
    }
}
