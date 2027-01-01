package mapreduce.logs

import mapreduce.Stats
import mapreduce.engine.SequentialEngine

import java.time.{OffsetDateTime, ZoneOffset}

class LogAnalyticsSuite extends munit.FunSuite:
  private val valid = """203.0.113.9 - - [31/Dec/2026:14:02:11 +0000] "GET /api/orders/42?x=1 HTTP/1.1" 200 512 37"""

  test("parses a well-formed line"):
    assertEquals(
      LogParser.parse(valid),
      Right(LogEntry("203.0.113.9", OffsetDateTime.of(2026, 12, 31, 14, 2, 11, 0, ZoneOffset.UTC), "GET", "/api/orders/42?x=1", 200, 512, 37))
    )

  test("normalises timestamps to UTC and treats '-' bytes as zero"):
    val line = """198.51.100.1 - bob [01/Jan/2027:01:30:00 +0200] "DELETE /x HTTP/1.1" 204 - 5"""
    val e    = LogParser.parse(line).fold(fail(_), identity)
    assertEquals(e.timestamp, OffsetDateTime.of(2026, 12, 31, 23, 30, 0, 0, ZoneOffset.UTC))
    assertEquals(e.bytes, 0L)

  test("rejects malformed lines with a reason instead of throwing"):
    val bad = List(
      ""                                                                                       -> "format",
      "garbage"                                                                                -> "format",
      """1.2.3.4 - - [31/Dec/2026:25:00:00 +0000] "GET / HTTP/1.1" 200 1 1"""                  -> "timestamp",
      """1.2.3.4 - - [31/Dec/2026:10:00:00 +0000] "GET / HTTP/1.1" 200 1 9999999999999999999""" -> "format"
    )
    bad.foreach((line, reason) => assert(LogParser.parse(line).left.exists(_.contains(reason)), line))

  test("format and parse round-trip on generated entries"):
    LogGenerator(seed = 3, malformedRate = 0).lines(500).foreach { line =>
      assertEquals(LogParser.parse(line).map(LogFormat.format), Right(line))
    }

  test("routes collapse ids, UUIDs and query strings"):
    assertEquals(LogAnalytics.route("/api/orders/42?x=1"), "/api/orders/:id")
    assertEquals(LogAnalytics.route("/u/3f2504e0-4f89-11d3-9a0c-0305e82c3301/photos/7#top"), "/u/:id/photos/:id")
    assertEquals(LogAnalytics.route("/"), "/")
    assertEquals(LogAnalytics.route("?q=1"), "/")
    assertEquals(LogAnalytics.route("//static//app.js"), "/static/app.js")

  test("the job aggregates every dimension in one pass"):
    val lines = Vector(
      """1.1.1.1 - - [31/Dec/2026:14:00:00 +0000] "GET /a/1 HTTP/1.1" 200 100 10""",
      """1.1.1.2 - - [31/Dec/2026:14:59:59 +0000] "GET /a/2 HTTP/1.1" 503 0 90""",
      """1.1.1.3 - - [31/Dec/2026:15:00:00 +0000] "POST /b HTTP/1.1" 404 50 20""",
      "not a log line"
    )
    val results = SequentialEngine().run(lines, LogAnalytics.job).fold(f => fail(f.message), identity)
    val report  = LogAnalytics.report(results, top = 1)

    assertEquals(report.overall, LogMetrics(3, 1, 150, Stats(3, 120, 10, 90)))
    assertEquals(report.malformedLines, 1L)
    assertEquals(report.byStatusClass.map((c, m) => c -> m.requests), Vector("2xx" -> 1L, "4xx" -> 1L, "5xx" -> 1L))
    assertEquals(report.topEndpoints.map((e, m) => (e.method, e.route, m.requests)), Vector(("GET", "/a/:id", 2L)))
    assertEquals(report.byHour.map((h, m) => h -> m.requests), Vector("2026-12-31T14:00Z" -> 2L, "2026-12-31T15:00Z" -> 1L))
    assertEqualsDouble(report.topEndpoints.head._2.errorRate, 0.5, 1e-9)

    val text = LogAnalytics.render(report)
    assert(text.contains("Parsed requests: 3   malformed lines: 1"), text)
    assert(text.contains("GET /a/:id"), text)

  test("the generator is deterministic and honours the malformed rate"):
    val a = LogGenerator(seed = 1, malformedRate = 0.1).lines(10_000)
    assertEquals(a, LogGenerator(seed = 1, malformedRate = 0.1).lines(10_000))
    val malformed = a.count(LogParser.parse(_).isLeft)
    assert(malformed > 800 && malformed < 1_200, s"malformed=$malformed")
    assertNotEquals(a, LogGenerator(seed = 2, malformedRate = 0.1).lines(10_000))
