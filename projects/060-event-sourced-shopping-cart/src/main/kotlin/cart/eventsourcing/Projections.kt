package cart.eventsourcing

/**
 * A read model built purely from the event log.
 *
 * Projections own their state, may denormalise freely and can be thrown away: [reset] followed by
 * a replay from position 0 must reproduce exactly the same state (see [ProjectionRunner.rebuild]).
 */
interface Projection<E> {
    val name: String

    fun apply(envelope: EventEnvelope<E>)

    fun reset()
}

/**
 * Feeds a [Projection] from an [EventStore], tracking a checkpoint (the last applied global
 * position) so each event is applied at most once even if [catchUp] is called repeatedly.
 */
class ProjectionRunner<E>(
    private val store: EventStore<E>,
    val projection: Projection<E>,
    private val batchSize: Int = 500,
) {
    init {
        require(batchSize > 0) { "batchSize must be positive" }
    }

    var checkpoint: Long = 0
        private set

    /** Applies every event appended since the last checkpoint; returns how many were applied. */
    fun catchUp(): Int {
        var applied = 0
        while (true) {
            val batch = store.readAll(afterPosition = checkpoint, limit = batchSize)
            if (batch.isEmpty()) return applied
            for (envelope in batch) {
                projection.apply(envelope)
                checkpoint = envelope.globalPosition
                applied++
            }
        }
    }

    /** Discards the read model and replays the whole log into it. */
    fun rebuild(): Int {
        projection.reset()
        checkpoint = 0
        return catchUp()
    }

    /** True when the projection has seen every event currently in the store. */
    fun isCaughtUp(): Boolean = checkpoint == store.lastPosition()
}
