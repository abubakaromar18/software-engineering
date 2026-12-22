package cart.eventsourcing

/**
 * An aggregate's state rehydrated from storage.
 *
 * @property version stream version the state reflects (used as the next append's expectation).
 * @property snapshotVersion version of the snapshot loading started from, or null for a full replay.
 * @property replayed number of events folded on top of the snapshot (or from scratch).
 */
data class Loaded<S>(
    val state: S,
    val version: Long,
    val snapshotVersion: Long?,
    val replayed: Int,
)

/** Outcome of handling one command. */
data class CommandResult<S, E>(
    val state: S,
    val version: Long,
    val appended: List<EventEnvelope<E>>,
    val attempts: Int,
    val snapshotTaken: Boolean,
)

/**
 * Loads and saves aggregates by combining an [EventStore] with an optional [SnapshotStore].
 *
 * Loading takes the latest snapshot (if any) and replays only the events recorded after it, so
 * the cost of a load is bounded by the snapshot interval instead of the stream length.
 */
class EventSourcedRepository<S, C, E>(
    private val aggregate: Aggregate<S, C, E>,
    private val events: EventStore<E>,
    private val snapshots: SnapshotStore<S>? = null,
    private val snapshotPolicy: SnapshotPolicy = SnapshotPolicy.NEVER,
    private val maxAttempts: Int = 3,
) {
    init {
        require(maxAttempts >= 1) { "maxAttempts must be at least 1" }
    }

    fun load(streamId: String): Loaded<S> {
        // A snapshot claiming to be ahead of the log is unusable (e.g. the log was restored from
        // an older backup); fall back to a full replay rather than trusting it.
        val snapshot = snapshots?.load(streamId)
            ?.takeIf { it.version <= events.streamVersion(streamId) }
        val fromVersion = (snapshot?.version ?: 0) + 1
        val tail = events.readStream(streamId, fromVersion)
        val state = aggregate.replay(tail.map { it.event }, snapshot?.state ?: aggregate.initialState)
        val version = tail.lastOrNull()?.streamVersion ?: snapshot?.version ?: 0
        return Loaded(state, version, snapshot?.version, tail.size)
    }

    /**
     * Loads the aggregate, runs [command] through [Aggregate.decide] and appends the resulting
     * events with an optimistic-concurrency check.
     *
     * On a [ConcurrencyException] the whole load–decide–append cycle is retried against the
     * fresher state, so the command is re-validated rather than blindly re-applied. Domain errors
     * thrown by `decide` are not retried.
     */
    fun handle(streamId: String, command: C): CommandResult<S, E> {
        var attempt = 1
        while (true) {
            val loaded = load(streamId)
            val decided = aggregate.decide(loaded.state, command)
            if (decided.isEmpty()) {
                // Idempotent no-op (e.g. setting a quantity to its current value).
                return CommandResult(loaded.state, loaded.version, emptyList(), attempt, false)
            }
            val expected = if (loaded.version == 0L) ExpectedVersion.NoStream else ExpectedVersion.Exactly(loaded.version)
            val appended = try {
                events.append(streamId, expected, decided)
            } catch (e: ConcurrencyException) {
                if (attempt >= maxAttempts) throw e
                attempt++
                continue
            }
            val newState = aggregate.replay(decided, loaded.state)
            val newVersion = appended.last().streamVersion
            val snapshotStore = snapshots
            val snap = snapshotStore != null && snapshotPolicy.shouldSnapshot(loaded.version, newVersion)
            if (snap) snapshotStore?.save(streamId, Snapshot(newVersion, newState))
            return CommandResult(newState, newVersion, appended, attempt, snap)
        }
    }
}
