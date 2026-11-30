package jobscheduler.limit

/**
 * Token bucket: holds up to [burst] tokens, gains one every [refillEvery] ticks, and each start
 * spends one. Allows short bursts while bounding the long-run rate to `1 / refillEvery`.
 *
 * Integer arithmetic on the logical clock keeps it exact; refills are credited lazily on access.
 */
class TokenBucketLimiter(private val burst: Int, private val refillEvery: Long) : StartLimiter {
    private var tokens = burst
    private var lastRefill = 0L
    private var lastSeen = Long.MIN_VALUE

    init {
        require(burst > 0 && refillEvery > 0) { "burst and refillEvery must be positive" }
    }

    override fun earliestAllowed(now: Long): Long {
        refill(now)
        return if (tokens > 0) now else lastRefill + refillEvery
    }

    override fun record(at: Long) {
        check(earliestAllowed(at) == at) { "rate limit exceeded at tick $at" }
        // A full bucket has no refill in progress; the refill clock starts when it is first drained.
        if (tokens == burst) lastRefill = at
        tokens--
    }

    private fun refill(now: Long) {
        require(now >= lastSeen) { "time went backwards: $now < $lastSeen" }
        lastSeen = now
        if (tokens == burst) return
        val earned = (now - lastRefill) / refillEvery
        if (earned <= 0) return
        if (tokens + earned >= burst) {
            tokens = burst
        } else {
            tokens += earned.toInt()
            lastRefill += earned * refillEvery
        }
    }
}
