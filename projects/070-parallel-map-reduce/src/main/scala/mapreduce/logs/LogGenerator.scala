package mapreduce.logs

import java.time.{OffsetDateTime, ZoneOffset}
import scala.util.Random

/** Generates realistic, reproducible access logs for demos, tests and
  * benchmarks. The same seed always yields the same lines.
  *
  * Client addresses come from the RFC 5737 documentation ranges, so generated
  * logs never contain a real person's IP.
  */
final class LogGenerator(seed: Long, malformedRate: Double = 0.005, start: OffsetDateTime = LogGenerator.DefaultStart):
  require(malformedRate >= 0 && malformedRate <= 1, s"malformedRate must be within [0, 1], got $malformedRate")

  import LogGenerator.*

  /** `count` lines spread evenly across the 24 hours after `start`. */
  def lines(count: Int): Vector[String] =
    require(count >= 0, s"count must be non-negative, got $count")
    val random = Random(seed)
    Vector.tabulate(count) { i =>
      if random.nextDouble() < malformedRate then Malformed(random.nextInt(Malformed.size))
      else LogFormat.format(entry(random, start.plusSeconds(i.toLong * SecondsPerDay / count.max(1))))
    }

  private def entry(random: Random, at: OffsetDateTime): LogEntry =
    val route  = pick(random)
    val path   = route.template.replace("{id}", (1 + random.nextInt(5000)).toString)
    val status = statusFor(random, route)
    LogEntry(
      clientIp = s"${Networks(random.nextInt(Networks.size))}.${1 + random.nextInt(254)}",
      timestamp = at,
      method = route.method,
      path = if random.nextInt(10) == 0 then s"$path?ref=campaign" else path,
      status = status,
      bytes = if status == 204 || status == 304 then 0 else route.bytes + random.nextInt(route.bytes),
      // Long-tailed latency: mostly near the route's base, occasionally 10× slower.
      latencyMillis = route.latency + (random.nextDouble() * route.latency).toLong +
        (if random.nextInt(50) == 0 then route.latency * 10L else 0L)
    )

  private def pick(random: Random): Route =
    var remaining = random.nextInt(TotalWeight)
    Routes.find { r => remaining -= r.weight; remaining < 0 }.get

  private def statusFor(random: Random, route: Route): Int =
    val roll = random.nextDouble()
    if roll < route.serverErrorRate then 500 + random.nextInt(4)
    else if roll < route.serverErrorRate + 0.04 then Seq(400, 401, 404, 429)(random.nextInt(4))
    else route.successStatus

object LogGenerator:
  val DefaultStart: OffsetDateTime = OffsetDateTime.of(2026, 12, 31, 0, 0, 0, 0, ZoneOffset.UTC)

  private val SecondsPerDay = 24L * 60 * 60

  private final case class Route(
      method: String,
      template: String,
      weight: Int,
      latency: Long,
      bytes: Int,
      serverErrorRate: Double,
      successStatus: Int = 200
  )

  private val Routes = Vector(
    Route("GET", "/", 25, 12, 4_000, 0.001),
    Route("GET", "/api/products", 20, 45, 9_000, 0.005),
    Route("GET", "/api/products/{id}", 18, 30, 2_500, 0.005),
    Route("POST", "/api/orders", 8, 120, 600, 0.03, successStatus = 201),
    Route("GET", "/api/orders/{id}", 10, 40, 1_200, 0.01),
    Route("DELETE", "/api/orders/{id}", 2, 60, 1, 0.02, successStatus = 204),
    Route("GET", "/static/app.js", 14, 3, 80_000, 0.0),
    Route("GET", "/health", 3, 1, 20, 0.0)
  )
  private val TotalWeight = Routes.map(_.weight).sum

  private val Networks = Vector("192.0.2", "198.51.100", "203.0.113")

  private val Malformed = Vector(
    "",
    "-- truncated line",
    """198.51.100.7 - - [31/Dec/2026:25:61:00 +0000] "GET / HTTP/1.1" 200 12 4""",
    """203.0.113.5 - - [31/Dec/2026:10:00:00 +0000] "GET /api/products HTTP/1.1" OK 12 4"""
  )
