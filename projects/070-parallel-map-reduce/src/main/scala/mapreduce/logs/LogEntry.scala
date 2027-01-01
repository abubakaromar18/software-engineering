package mapreduce.logs

import java.time.format.DateTimeFormatter
import java.time.{OffsetDateTime, ZoneOffset}
import java.util.Locale
import scala.util.Try

/** One parsed access-log request. */
final case class LogEntry(
    clientIp: String,
    timestamp: OffsetDateTime,
    method: String,
    path: String,
    status: Int,
    bytes: Long,
    latencyMillis: Long
)

/** The line format: Common Log Format plus a trailing latency in milliseconds,
  * as nginx writes with a `$request_time`-style field:
  *
  * {{{
  * 203.0.113.9 - - [31/Dec/2026:14:02:11 +0000] "GET /api/orders/42 HTTP/1.1" 200 512 37
  * }}}
  */
object LogFormat:
  val Timestamp: DateTimeFormatter = DateTimeFormatter.ofPattern("dd/MMM/yyyy:HH:mm:ss Z", Locale.ENGLISH)

  def format(e: LogEntry): String =
    val bytes = if e.bytes == 0 then "-" else e.bytes.toString
    s"""${e.clientIp} - - [${Timestamp.format(e.timestamp)}] "${e.method} ${e.path} HTTP/1.1" ${e.status} $bytes ${e.latencyMillis}"""

/** Parses log lines. It never throws: a bad line becomes a `Left` with a
  * reason, so one corrupt line cannot fail a multi-gigabyte job. It is counted
  * instead, under `Dimension.Malformed`. Numeric fields are capped at 18
  * digits so `toLong` cannot overflow. */
object LogParser:
  private val Line =
    """^(\S+) \S+ \S+ \[([^\]]+)\] "([A-Z]+) (\S+) [^"]*" (\d{3}) (\d{1,18}|-) (\d{1,18})$""".r

  def parse(line: String): Either[String, LogEntry] = line match
    case Line(ip, ts, method, path, status, bytes, latency) =>
      Try(OffsetDateTime.parse(ts, LogFormat.Timestamp)).toEither.left
        .map(_ => s"invalid timestamp '$ts'")
        .map { at =>
          LogEntry(
            clientIp = ip,
            timestamp = at.withOffsetSameInstant(ZoneOffset.UTC),
            method = method,
            path = path,
            status = status.toInt,
            bytes = if bytes == "-" then 0L else bytes.toLong,
            latencyMillis = latency.toLong
          )
        }
    case _ => Left("line does not match the access-log format")
