package jobscheduler

import jobscheduler.limit.SlidingWindowLimiter
import jobscheduler.limit.TokenBucketLimiter
import org.junit.Assert.assertEquals
import org.junit.Test

class LimiterTest {

    @Test
    fun `sliding window allows N starts per window`() {
        val limiter = SlidingWindowLimiter(maxStarts = 2, window = 10)
        limiter.record(0)
        limiter.record(3)
        assertEquals("third start waits until the first leaves the window", 10L, limiter.earliestAllowed(4))
        assertEquals(10L, limiter.earliestAllowed(10))
        limiter.record(10)
        assertEquals(13L, limiter.earliestAllowed(10))
        assertEquals(15L, limiter.earliestAllowed(15))
    }

    @Test
    fun `token bucket allows a burst and then the refill rate`() {
        val limiter = TokenBucketLimiter(burst = 3, refillEvery = 4)
        repeat(3) { limiter.record(1) }
        assertEquals(5L, limiter.earliestAllowed(1))
        limiter.record(5)
        assertEquals(9L, limiter.earliestAllowed(5))
        assertEquals("partial refill credit is kept", 9L, limiter.earliestAllowed(8))
        // Long idle refills to the burst size but no further.
        assertEquals(100L, limiter.earliestAllowed(100))
        repeat(3) { limiter.record(100) }
        assertEquals(104L, limiter.earliestAllowed(100))
    }

    @Test(expected = IllegalStateException::class)
    fun `recording over the limit is a programming error`() {
        val limiter = TokenBucketLimiter(burst = 1, refillEvery = 5)
        limiter.record(0)
        limiter.record(1)
    }

    @Test(expected = IllegalArgumentException::class)
    fun `time must not go backwards`() {
        val limiter = SlidingWindowLimiter(1, 5)
        limiter.earliestAllowed(10)
        limiter.earliestAllowed(9)
    }
}
