package mapreduce.logs

import mapreduce.{Job, Monoid, Ranking, Stats, Table}

import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit

/** The axes one log line is aggregated along. Using a single composite key
  * type lets one pass over the input feed every report section, and each line
  * is parsed exactly once. */
enum Dimension:
  case Overall
  case StatusClass(label: String)
  case Endpoint(method: String, route: String)
  case Hour(start: String)
  case Malformed

/** Metrics for one dimension value. Every field is a decomposable aggregate,
  * so the whole record is a (commutative) monoid. */
final case class LogMetrics(requests: Long, serverErrors: Long, bytes: Long, latency: Stats):
  def errorRate: Double = if requests == 0 then 0.0 else serverErrors.toDouble / requests

object LogMetrics:
  def of(entry: LogEntry): LogMetrics =
    LogMetrics(1, if entry.status >= 500 then 1 else 0, entry.bytes, Stats.of(entry.latencyMillis))

  /** A malformed line still counts as one request, with no other data. */
  val malformed: LogMetrics = LogMetrics(1, 0, 0, Stats.empty)

  given Monoid[LogMetrics] = Monoid.instance(LogMetrics(0, 0, 0, Stats.empty)) { (a, b) =>
    LogMetrics(
      a.requests + b.requests,
      a.serverErrors + b.serverErrors,
      a.bytes + b.bytes,
      Monoid[Stats].combine(a.latency, b.latency)
    )
  }

object LogAnalytics:
  private val HourKey = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH':00Z'")
  private val IdSegment = """\d+|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}""".r

  /** Collapses concrete paths into routes, so `/orders/17?x=1` and
    * `/orders/42` aggregate together as `/orders/:id`. Without this the
    * endpoint dimension would have one key per resource id. */
  def route(path: String): String =
    val bare = path.takeWhile(c => c != '?' && c != '#')
    if bare.isEmpty || bare == "/" then "/"
    else
      bare
        .split('/')
        .filter(_.nonEmpty)
        .map(segment => if IdSegment.matches(segment) then ":id" else segment)
        .mkString("/", "/", "")

  val job: Job[String, Dimension, LogMetrics] = Job("log-analytics") { line =>
    LogParser.parse(line) match
      case Right(entry) =>
        val metrics = LogMetrics.of(entry)
        List(
          Dimension.Overall                                       -> metrics,
          Dimension.StatusClass(s"${entry.status / 100}xx")       -> metrics,
          Dimension.Endpoint(entry.method, route(entry.path))     -> metrics,
          Dimension.Hour(HourKey.format(entry.timestamp.truncatedTo(ChronoUnit.HOURS))) -> metrics
        )
      case Left(_) => List(Dimension.Malformed -> LogMetrics.malformed)
  }

  /** The reduced results, reshaped for presentation. */
  final case class Report(
      overall: LogMetrics,
      malformedLines: Long,
      byStatusClass: Vector[(String, LogMetrics)],
      topEndpoints: Vector[(Dimension.Endpoint, LogMetrics)],
      byHour: Vector[(String, LogMetrics)]
  )

  def report(results: Map[Dimension, LogMetrics], top: Int): Report =
    given Ordering[LogMetrics]         = Ordering.by(_.requests)
    given Ordering[Dimension.Endpoint] = Ordering.by(e => (e.route, e.method))
    val endpoints = results.collect { case (e: Dimension.Endpoint, m) => e -> m }
    Report(
      overall = results.getOrElse(Dimension.Overall, Monoid[LogMetrics].empty),
      malformedLines = results.get(Dimension.Malformed).fold(0L)(_.requests),
      byStatusClass = results.collect { case (Dimension.StatusClass(c), m) => c -> m }.toVector.sortBy(_._1),
      topEndpoints = Ranking.top(endpoints, top),
      byHour = results.collect { case (Dimension.Hour(h), m) => h -> m }.toVector.sortBy(_._1)
    )

  def render(report: Report): String =
    def row(label: String, m: LogMetrics): Seq[String] = Seq(
      label,
      m.requests.toString,
      f"${m.errorRate * 100}%.2f%%",
      m.latency.mean.fold("-")(v => f"$v%.1f"),
      if m.latency.count == 0 then "-" else m.latency.max.toString,
      m.bytes.toString
    )
    val headers = Seq("", "requests", "5xx", "mean ms", "max ms", "bytes")
    val o       = report.overall
    s"""Parsed requests: ${o.requests}   malformed lines: ${report.malformedLines}   5xx rate: ${f"${o.errorRate * 100}%.2f"}%
       |
       |By status class
       |${Table.render(headers, report.byStatusClass.map(row))}
       |
       |Top ${report.topEndpoints.size} endpoints
       |${Table.render(headers, report.topEndpoints.map((e, m) => row(s"${e.method} ${e.route}", m)))}
       |
       |By hour (UTC)
       |${Table.render(headers, report.byHour.map(row))}""".stripMargin
