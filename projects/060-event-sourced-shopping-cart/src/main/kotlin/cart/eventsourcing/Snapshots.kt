package cart.eventsourcing

/** Aggregate state captured after the event at [version] was applied. */
data class Snapshot<S>(val version: Long, val state: S)

/**
 * Storage for snapshots. Snapshots are a *cache*: the event log stays the source of truth, so a
 * store may lose or refuse a snapshot at any time and loading must still be correct.
 */
interface SnapshotStore<S> {
    fun load(streamId: String): Snapshot<S>?

    fun save(streamId: String, snapshot: Snapshot<S>)
}

/** Decides when the repository should write a fresh snapshot. */
fun interface SnapshotPolicy {
    /** Called after a successful append that moved the stream from [before] to [after]. */
    fun shouldSnapshot(before: Long, after: Long): Boolean

    companion object {
        val NEVER = SnapshotPolicy { _, _ -> false }

        /**
         * Snapshot whenever the stream crosses a multiple of [n] events. Using a boundary crossing
         * (rather than `after % n == 0`) still fires when a single batch jumps past the multiple.
         */
        fun everyNEvents(n: Int): SnapshotPolicy {
            require(n > 0) { "snapshot interval must be positive, was $n" }
            return SnapshotPolicy { before, after -> after / n > before / n }
        }
    }
}

class InMemorySnapshotStore<S> : SnapshotStore<S> {
    private val snapshots = java.util.concurrent.ConcurrentHashMap<String, Snapshot<S>>()

    override fun load(streamId: String): Snapshot<S>? = snapshots[streamId]

    override fun save(streamId: String, snapshot: Snapshot<S>) {
        // Never let an older snapshot overwrite a newer one written by a concurrent handler.
        snapshots.merge(streamId, snapshot) { old, new -> if (new.version >= old.version) new else old }
    }
}
