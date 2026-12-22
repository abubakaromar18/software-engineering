package cart.codec

import java.net.URLDecoder
import java.net.URLEncoder
import java.nio.charset.StandardCharsets.UTF_8

/**
 * A schema-tagged, flat key/value representation of a payload, e.g. an event or a snapshot.
 *
 * Text form: `Type@version?key=value&key=value` with keys and values URL-encoded, so a record
 * always fits on one line and survives arbitrary user text (spaces, `&`, `=`, newlines).
 * Field order is preserved, which keeps the log human-diffable.
 */
data class Record(val type: String, val schemaVersion: Int, val fields: Map<String, String>) {
    init {
        require(TYPE.matches(type)) { "invalid record type '$type'" }
        require(schemaVersion >= 1) { "schema version must be >= 1" }
    }

    fun field(key: String): String =
        fields[key] ?: throw CodecException("$type@$schemaVersion is missing field '$key'")

    fun intField(key: String): Int =
        field(key).toIntOrNull() ?: throw CodecException("$type.$key is not an integer")

    fun longField(key: String): Long =
        field(key).toLongOrNull() ?: throw CodecException("$type.$key is not an integer")

    fun encode(): String = buildString {
        append(type).append('@').append(schemaVersion)
        if (fields.isNotEmpty()) {
            append('?')
            fields.entries.joinTo(this, "&") { (k, v) -> "${enc(k)}=${enc(v)}" }
        }
    }

    companion object {
        private val TYPE = Regex("[A-Za-z][A-Za-z0-9]*")

        fun decode(text: String): Record {
            val (head, query) = text.split('?', limit = 2).let { it[0] to it.getOrNull(1) }
            val at = head.lastIndexOf('@')
            if (at <= 0) throw CodecException("record has no '@version': '$text'")
            val version = head.substring(at + 1).toIntOrNull()
                ?: throw CodecException("bad schema version in '$text'")
            val fields = LinkedHashMap<String, String>()
            if (!query.isNullOrEmpty()) {
                for (pair in query.split('&')) {
                    val eq = pair.indexOf('=')
                    if (eq < 0) throw CodecException("field without '=' in '$text'")
                    fields[dec(pair.substring(0, eq))] = dec(pair.substring(eq + 1))
                }
            }
            return try {
                Record(head.substring(0, at), version, fields)
            } catch (e: IllegalArgumentException) {
                throw CodecException(e.message ?: "invalid record", e)
            }
        }

        private fun enc(s: String) = URLEncoder.encode(s, UTF_8)

        private fun dec(s: String) = try {
            URLDecoder.decode(s, UTF_8)
        } catch (e: IllegalArgumentException) {
            throw CodecException("bad escape sequence in '$s'", e)
        }
    }
}

class CodecException(message: String, cause: Throwable? = null) : RuntimeException(message, cause)

/** Converts a payload to and from a [Record]. */
interface Codec<T> {
    fun toRecord(value: T): Record

    fun fromRecord(record: Record): T

    fun encode(value: T): String = toRecord(value).encode()

    fun decode(text: String): T = fromRecord(Record.decode(text))
}
