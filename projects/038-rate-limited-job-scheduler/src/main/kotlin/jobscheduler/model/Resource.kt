package jobscheduler.model

import jobscheduler.limit.SlidingWindowLimiter
import jobscheduler.limit.StartLimiter
import jobscheduler.limit.TokenBucketLimiter

/**
 * A shared, capacity-bounded resource such as a database connection pool or a third-party API.
 *
 * Two independent constraints apply:
 *  - [capacity]: how many units may be held *concurrently* (a semaphore);
 *  - [rateLimit]: how often a job holding this resource may *start* (a throttle).
 */
data class Resource(
    val name: String,
    val capacity: Int,
    val rateLimit: RateLimit? = null,
) {
    init {
        require(name.isNotBlank()) { "resource name must not be blank" }
        require(capacity > 0) { "resource '$name': capacity must be positive, was $capacity" }
    }
}

/**
 * Declarative description of a start-rate limit. It is a value (comparable, printable) and acts
 * as a factory for fresh, stateful [StartLimiter]s, so the scheduler and the validator can each
 * replay the same rule independently.
 */
sealed interface RateLimit {
    fun newLimiter(): StartLimiter

    /** At most [maxStarts] starts within any [window] consecutive ticks. */
    data class SlidingWindow(val maxStarts: Int, val window: Long) : RateLimit {
        init {
            require(maxStarts > 0) { "sliding window: maxStarts must be positive" }
            require(window > 0) { "sliding window: window must be positive" }
        }

        override fun newLimiter(): StartLimiter = SlidingWindowLimiter(maxStarts, window)
        override fun toString() = "$maxStarts starts / $window ticks"
    }

    /** Bursts of up to [burst] starts, refilled at one token every [refillEvery] ticks. */
    data class TokenBucket(val burst: Int, val refillEvery: Long) : RateLimit {
        init {
            require(burst > 0) { "token bucket: burst must be positive" }
            require(refillEvery > 0) { "token bucket: refill period must be positive" }
        }

        override fun newLimiter(): StartLimiter = TokenBucketLimiter(burst, refillEvery)
        override fun toString() = "bucket of $burst, +1 every $refillEvery ticks"
    }
}
