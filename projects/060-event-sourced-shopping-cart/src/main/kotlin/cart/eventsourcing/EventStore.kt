package cart.eventsourcing

import java.time.Instant

/**
 * An event as persisted: the domain payload plus the metadata the store assigns.
 *
 * @property streamVersion 1-based position of the event inside its own stream.
 * @property globalPosition 1-based position across *all* streams; projections use it as a
 *   checkpoint, so it must be strictly increasing in append order.
 */
data class EventEnvelope<E>(
    val streamId: String,
    val streamVersion: Long,
    val globalPosition: Long,
    val recordedAt: Instant,
    val event: E,
)

/** Optimistic-concurrency expectation passed to [EventStore.append]. */
sealed interface ExpectedVersion {
    /** Append unconditionally (use sparingly: it gives up conflict detection). */
    data object Any : ExpectedVersion

    /** The stream must not exist yet. */
    data object NoStream : ExpectedVersion

    /** The stream's current version must be exactly [version]. */
    data class Exactly(val version: Long) : ExpectedVersion
}

/** Thrown when an append's [ExpectedVersion] does not match the stream's actual version. */
class ConcurrencyException(
    val streamId: String,
    val expected: ExpectedVersion,
    val actual: Long,
) : RuntimeException("stream '$streamId': expected $expected but current version is $actual")

/**
 * Append-only log of events, partitioned into streams (one per aggregate instance).
 *
 * Appends are atomic per call: either every event in the batch is stored or none is.
 */
interface EventStore<E> {
    /** Appends [events] to [streamId] and returns the stored envelopes. */
    fun append(streamId: String, expected: ExpectedVersion, events: List<E>): List<EventEnvelope<E>>

    /** Events of one stream with `streamVersion >= fromVersion`, in order. */
    fun readStream(streamId: String, fromVersion: Long = 1): List<EventEnvelope<E>>

    /** Events of all streams with `globalPosition > afterPosition`, in global order. */
    fun readAll(afterPosition: Long = 0, limit: Int = Int.MAX_VALUE): List<EventEnvelope<E>>

    /** Current version of [streamId]; 0 when the stream does not exist. */
    fun streamVersion(streamId: String): Long

    /** Position of the most recently appended event; 0 for an empty store. */
    fun lastPosition(): Long
}

/** Shared optimistic-concurrency check so every store implementation agrees on semantics. */
internal fun checkExpectedVersion(streamId: String, expected: ExpectedVersion, actual: Long) {
    val ok = when (expected) {
        ExpectedVersion.Any -> true
        ExpectedVersion.NoStream -> actual == 0L
        is ExpectedVersion.Exactly -> actual == expected.version
    }
    if (!ok) throw ConcurrencyException(streamId, expected, actual)
}
