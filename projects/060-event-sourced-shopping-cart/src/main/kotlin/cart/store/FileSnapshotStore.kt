package cart.store

import cart.codec.Codec
import cart.codec.CodecException
import cart.eventsourcing.Snapshot
import cart.eventsourcing.SnapshotStore
import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardCopyOption.ATOMIC_MOVE
import java.nio.file.StandardCopyOption.REPLACE_EXISTING

/**
 * One file per stream (`<dir>/<streamId>.snap`) holding `version` and the encoded state.
 *
 * Writes go to a temp file that is atomically renamed into place, so readers never see a half
 * written snapshot. Any unreadable snapshot is treated as absent: the event log can always
 * rebuild the state, so a broken cache entry must never break a load.
 */
class FileSnapshotStore<S>(private val dir: Path, private val codec: Codec<S>) : SnapshotStore<S> {
    init {
        Files.createDirectories(dir)
    }

    override fun load(streamId: String): Snapshot<S>? {
        val file = fileFor(streamId)
        if (!Files.exists(file)) return null
        return try {
            val (version, payload) = Files.readString(file).trimEnd('\n').split('\n', limit = 2)
            Snapshot(version.toLong(), codec.decode(payload))
        } catch (e: CodecException) {
            null
        } catch (e: IndexOutOfBoundsException) {
            null
        } catch (e: IllegalArgumentException) {
            null
        }
    }

    override fun save(streamId: String, snapshot: Snapshot<S>) {
        val target = fileFor(streamId)
        val existing = load(streamId)
        if (existing != null && existing.version > snapshot.version) return
        val tmp = Files.createTempFile(dir, "$streamId.", ".tmp")
        try {
            Files.writeString(tmp, "${snapshot.version}\n${codec.encode(snapshot.state)}\n")
            Files.move(tmp, target, ATOMIC_MOVE, REPLACE_EXISTING)
        } catch (e: IOException) {
            Files.deleteIfExists(tmp)
            throw e
        }
    }

    private fun fileFor(streamId: String): Path {
        require(SAFE.matches(streamId)) { "stream id '$streamId' is not safe as a file name" }
        return dir.resolve("$streamId.snap")
    }

    companion object {
        private val SAFE = Regex("[A-Za-z0-9_-]{1,100}")
    }
}
