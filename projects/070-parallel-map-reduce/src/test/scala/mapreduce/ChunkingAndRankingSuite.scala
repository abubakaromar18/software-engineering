package mapreduce

import scala.util.Random

class ChunkingAndRankingSuite extends munit.FunSuite:

  test("split covers the input exactly once, in order, with balanced sizes"):
    for
      size <- 0 to 40
      n    <- 1 to 12
    do
      val items  = Vector.range(0, size)
      val chunks = Chunking.split(items, n)
      assertEquals(chunks.flatten, items, s"size=$size n=$n")
      assert(chunks.forall(_.nonEmpty), s"no empty chunks for size=$size n=$n")
      assertEquals(chunks.size, n min size)
      if chunks.nonEmpty then assert(chunks.map(_.size).max - chunks.map(_.size).min <= 1)

  test("split rejects a non-positive chunk count"):
    intercept[IllegalArgumentException](Chunking.split(Vector(1), 0))

  test("top returns the highest values, breaking ties by key"):
    val counts = Map("pear" -> 3L, "apple" -> 3L, "fig" -> 9L, "kiwi" -> 1L, "date" -> 3L)
    assertEquals(Ranking.top(counts, 3), Vector("fig" -> 9L, "apple" -> 3L, "date" -> 3L))
    assertEquals(Ranking.top(counts, 0), Vector.empty)
    assertEquals(Ranking.top(counts, 99).size, counts.size)

  test("top agrees with a full sort on random data"):
    val random = Random(11)
    (1 to 50).foreach { _ =>
      val counts = Map.from((1 to random.nextInt(200)).map(_ => random.alphanumeric.take(3).mkString -> random.nextInt(20).toLong))
      val n      = 1 + random.nextInt(15)
      val sorted = counts.toVector.sortBy((k, v) => (-v, k)).take(n)
      assertEquals(Ranking.top(counts, n), sorted)
    }

  test("Table pads columns and right-aligns numbers"):
    val rendered = Table.render(Seq("word", "count"), Seq(Seq("a", "10"), Seq("bbb", "2")))
    assertEquals(rendered, "word  count\n----  -----\na        10\nbbb       2")
