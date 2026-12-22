package cart.store

import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.EventStore
import cart.eventsourcing.ExpectedVersion
import cart.eventsourcing.checkExpectedVersion
import java.time.Clock

/**
 * Thread-safe in-memory event store. Also the in-memory index behind [FileEventStore], which is
 * why appending is split into [prepare] (validate and assign positions) and [commit] (publish):
 * the file store makes the batch durable between the two steps.
 */
class InMemoryEventStore<E>(private val clock: Clock = Clock.systemUTC()) : EventStore<E> {
    private val log = ArrayList<EventEnvelope<E>>()
    private val streams = HashMap<String, MutableList<EventEnvelope<E>>>()

    override fun append(streamId: String, expected: ExpectedVersion, events: List<E>): List<EventEnvelope<E>> =
        synchronized(this) { prepare(streamId, expected, events).also(::commit) }

    /** Validates the expectation and builds envelopes without changing the store. */
    internal fun prepare(streamId: String, expected: ExpectedVersion, events: List<E>): List<EventEnvelope<E>> =
        synchronized(this) {
            require(streamId.isNotBlank() && streamId.none { it.isWhitespace() }) { "invalid stream id '$streamId'" }
            require(events.isNotEmpty()) { "cannot append an empty batch" }
            val current = streamVersion(streamId)
            checkExpectedVersion(streamId, expected, current)
            val now = clock.instant()
            val base = lastPosition()
            events.mapIndexed { i, e -> EventEnvelope(streamId, current + i + 1, base + i + 1, now, e) }
        }

    /** Publishes envelopes produced by [prepare] (or recovered from disk) in order. */
    internal fun commit(envelopes: List<EventEnvelope<E>>) = synchronized(this) {
        for (env in envelopes) {
            check(env.globalPosition == lastPosition() + 1) { "non-contiguous global position ${env.globalPosition}" }
            check(env.streamVersion == streamVersion(env.streamId) + 1) { "non-contiguous version in ${env.streamId}" }
            log += env
            streams.getOrPut(env.streamId) { ArrayList() } += env
        }
    }

    override fun readStream(streamId: String, fromVersion: Long): List<EventEnvelope<E>> = synchronized(this) {
        val stream = streams[streamId] ?: return emptyList()
        // Versions are 1-based and contiguous, so the index is version - 1.
        val from = (fromVersion - 1).coerceIn(0, stream.size.toLong()).toInt()
        stream.subList(from, stream.size).toList()
    }

    override fun readAll(afterPosition: Long, limit: Int): List<EventEnvelope<E>> = synchronized(this) {
        require(limit > 0) { "limit must be positive" }
        val from = afterPosition.coerceIn(0, log.size.toLong()).toInt()
        val to = (from.toLong() + limit).coerceAtMost(log.size.toLong()).toInt()
        log.subList(from, to).toList()
    }

    override fun streamVersion(streamId: String): Long = synchronized(this) { streams[streamId]?.size?.toLong() ?: 0 }

    override fun lastPosition(): Long = synchronized(this) { log.size.toLong() }

    /** Ids of every stream, in order of first appearance. */
    fun streamIds(): List<String> = synchronized(this) { log.map { it.streamId }.distinct() }
}
