package jobscheduler.limit

/**
 * Throttles how often something may start, on a logical clock.
 *
 * Calls must use non-decreasing timestamps: the scheduler only moves time forward, and that
 * assumption lets implementations discard history instead of keeping it forever.
 */
interface StartLimiter {
    /** The earliest tick at or after [now] at which one more start would be allowed. */
    fun earliestAllowed(now: Long): Long

    /** Records a start at [at]. Callers must first check that `earliestAllowed(at) == at`. */
    fun record(at: Long)
}
