package cart.store

import cart.codec.Codec
import cart.codec.CodecException
import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.EventStore
import cart.eventsourcing.ExpectedVersion
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import java.nio.charset.StandardCharsets.UTF_8
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardOpenOption.APPEND
import java.nio.file.StandardOpenOption.CREATE
import java.nio.file.StandardOpenOption.WRITE
import java.time.Clock
import java.time.Instant
import java.util.zip.CRC32

/** The log contains a damaged entry that is followed by valid data, so it cannot be auto-repaired. */
class CorruptLogException(message: String) : RuntimeException(message)

/**
 * Durable event store backed by a single append-only, line-oriented file.
 *
 * Each event is one line of tab-separated columns:
 *
 * ```
 * crc32  position  streamId  version  recordedAt  commit  payload
 * ```
 *
 * - `crc32` covers the rest of the line and detects torn or corrupted writes.
 * - `commit` is `1` only on the *last* event of an append batch. On open, any events after the
 *   last commit marker belong to a batch that never finished writing and are truncated away.
 *   That is what makes multi-event appends atomic across crashes.
 *
 * The whole log is indexed in memory on open (via [InMemoryEventStore]), trading start-up time
 * and memory for simple, fast reads. Single-process only: there is no cross-process file lock.
 */
class FileEventStore<E> private constructor(
    path: Path,
    private val codec: Codec<E>,
    private val fsync: Boolean,
    private val index: InMemoryEventStore<E>,
) : EventStore<E> by index, AutoCloseable {
    private val channel: FileChannel = FileChannel.open(path, CREATE, WRITE, APPEND)

    /** How many bytes of an unfinished trailing batch were discarded when the log was opened. */
    var recoveredBytes: Long = 0
        private set

    override fun append(streamId: String, expected: ExpectedVersion, events: List<E>): List<EventEnvelope<E>> =
        synchronized(this) {
            val envelopes = index.prepare(streamId, expected, events)
            val text = buildString {
                envelopes.forEachIndexed { i, env -> append(formatLine(env, commit = i == envelopes.lastIndex)).append('\n') }
            }
            val buffer = ByteBuffer.wrap(text.toByteArray(UTF_8))
            while (buffer.hasRemaining()) channel.write(buffer)
            if (fsync) channel.force(false)
            // Only publish to readers once the batch is on disk.
            index.commit(envelopes)
            envelopes
        }

    override fun close() = channel.close()

    private fun formatLine(env: EventEnvelope<E>, commit: Boolean): String {
        val body = listOf(
            env.globalPosition, env.streamId, env.streamVersion, env.recordedAt, if (commit) 1 else 0, codec.encode(env.event),
        ).joinToString("\t")
        return "${crc(body)}\t$body"
    }

    companion object {
        /**
         * Opens (creating if needed) the log at [path], replaying it into memory and repairing an
         * unfinished trailing batch. Set [fsync] to false only for tests and demos.
         */
        fun <E> open(path: Path, codec: Codec<E>, clock: Clock = Clock.systemUTC(), fsync: Boolean = true): FileEventStore<E> {
            path.toAbsolutePath().parent?.let(Files::createDirectories)
            val index = InMemoryEventStore<E>(clock)
            val validBytes = if (Files.exists(path)) recover(path, codec, index) else 0L
            val discarded = if (Files.exists(path)) Files.size(path) - validBytes else 0L
            if (discarded > 0) FileChannel.open(path, WRITE).use { it.truncate(validBytes) }
            return FileEventStore(path, codec, fsync, index).also { it.recoveredBytes = discarded }
        }

        /** Loads committed batches into [index]; returns the byte length of the valid prefix. */
        private fun <E> recover(path: Path, codec: Codec<E>, index: InMemoryEventStore<E>): Long {
            val bytes = Files.readAllBytes(path)
            var offset = 0
            var committedEnd = 0L
            val pending = ArrayList<EventEnvelope<E>>()
            var lineNo = 0
            while (offset < bytes.size) {
                lineNo++
                val nl = indexOf(bytes, '\n'.code.toByte(), offset)
                if (nl < 0) break // torn final line: no newline was written
                val line = String(bytes, offset, nl - offset, UTF_8)
                val parsed = parseLine(line, codec)
                if (parsed == null) {
                    // A bad line is tolerable only if nothing committed follows it.
                    if (hasCommittedLineAfter(bytes, nl + 1, codec)) {
                        throw CorruptLogException("$path: line $lineNo is corrupt but later data is intact")
                    }
                    break
                }
                pending += parsed.first
                offset = nl + 1
                if (parsed.second) {
                    index.commit(pending)
                    pending.clear()
                    committedEnd = offset.toLong()
                }
            }
            return committedEnd
        }

        private fun <E> hasCommittedLineAfter(bytes: ByteArray, start: Int, codec: Codec<E>): Boolean {
            var offset = start
            while (offset < bytes.size) {
                val nl = indexOf(bytes, '\n'.code.toByte(), offset)
                if (nl < 0) return false
                if (parseLine(String(bytes, offset, nl - offset, UTF_8), codec)?.second == true) return true
                offset = nl + 1
            }
            return false
        }

        /** Returns the envelope and its commit flag, or null when the line is damaged. */
        private fun <E> parseLine(line: String, codec: Codec<E>): Pair<EventEnvelope<E>, Boolean>? {
            val tab = line.indexOf('\t')
            if (tab < 0) return null
            val body = line.substring(tab + 1)
            if (line.substring(0, tab) != crc(body)) return null
            val cols = body.split('\t')
            if (cols.size != 6) return null
            // The checksum matched, so a failure below is a real schema problem, not a torn write.
            val envelope = try {
                EventEnvelope(cols[1], cols[2].toLong(), cols[0].toLong(), Instant.parse(cols[3]), codec.decode(cols[5]))
            } catch (e: CodecException) {
                throw CorruptLogException("cannot decode event at position ${cols[0]}: ${e.message}")
            }
            return envelope to (cols[4] == "1")
        }

        private fun crc(text: String): String =
            CRC32().apply { update(text.toByteArray(UTF_8)) }.value.toString(16).padStart(8, '0')

        private fun indexOf(bytes: ByteArray, b: Byte, from: Int): Int {
            for (i in from until bytes.size) if (bytes[i] == b) return i
            return -1
        }
    }
}
