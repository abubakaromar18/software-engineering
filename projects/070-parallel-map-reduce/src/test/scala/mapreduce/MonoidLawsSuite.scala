package mapreduce

import mapreduce.logs.LogMetrics

import scala.util.Random

/** The engines are only correct if every reducer is a commutative monoid, so
  * the laws are checked on many random samples for each shipped instance. */
class MonoidLawsSuite extends munit.FunSuite:
  private val random = Random(2027)

  private def checkLaws[A](name: String, gen: () => A)(using m: Monoid[A]): Unit =
    test(s"$name: identity, associativity and commutativity"):
      (1 to 500).foreach { _ =>
        val (x, y, z) = (gen(), gen(), gen())
        assertEquals(m.combine(m.empty, x), x, "left identity")
        assertEquals(m.combine(x, m.empty), x, "right identity")
        assertEquals(m.combine(m.combine(x, y), z), m.combine(x, m.combine(y, z)), "associativity")
        assertEquals(m.combine(x, y), m.combine(y, x), "commutativity")
      }

  private def stats(): Stats =
    Vector.fill(random.nextInt(4))(Stats.of(random.nextInt(10_000).toLong)).foldLeft(Stats.empty)(Monoid[Stats].combine)

  checkLaws[Long]("Long", () => random.nextLong() >> 2)
  checkLaws[Int]("Int", () => random.nextInt())
  checkLaws[Stats]("Stats", () => stats())
  checkLaws[LogMetrics](
    "LogMetrics",
    () => LogMetrics(random.nextInt(100), random.nextInt(10), random.nextInt(1_000_000), stats())
  )

  test("Stats derives the mean and is empty-safe"):
    val s = Seq(10L, 20L, 60L).map(Stats.of).foldLeft(Stats.empty)(Monoid[Stats].combine)
    assertEquals(s, Stats(count = 3, sum = 90, min = 10, max = 60))
    assertEquals(s.mean, Some(30.0))
    assertEquals(Stats.empty.mean, None)
