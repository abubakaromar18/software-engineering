package mapreduce.engine

import mapreduce.logs.{LogAnalytics, LogGenerator}
import mapreduce.wordcount.{Tokenizer, WordCount}
import mapreduce.{Job, Stats}

import scala.util.{Random, Using}

/** The central correctness property: every engine, at every parallelism,
  * returns exactly what the sequential engine returns. */
class EngineEquivalenceSuite extends munit.FunSuite:
  private val parallelisms = Seq(1, 2, 3, 8)
  private val configs =
    for
      p      <- parallelisms
      chunks <- Seq(1, 4)
    yield EngineConfig(parallelism = p, chunksPerWorker = chunks)

  private def assertAllEnginesAgree[In, K, V](input: Vector[In], job: Job[In, K, V])(using munit.Location): Map[K, V] =
    val expected = SequentialEngine().run(input, job).fold(f => fail(f.message), identity)
    for
      config <- configs
      kind   <- EngineKind.values
    do
      val actual = Using.resource(kind.create(config))(_.run(input, job))
      assertEquals(actual, Right(expected), s"${kind.label} with $config")
    expected

  test("word count over random text"):
    val random = Random(5)
    val vocab  = Vector.fill(300)(random.alphanumeric.filter(_.isLetter).take(1 + random.nextInt(8)).mkString)
    val lines  = Vector.fill(3_000)(Vector.fill(random.nextInt(15))(vocab(random.nextInt(vocab.size))).mkString(" "))
    val counts = assertAllEnginesAgree(lines, WordCount.job(Tokenizer()))
    assertEquals(counts.values.sum, lines.map(_.split(" ").count(_.nonEmpty).toLong).sum)

  test("log analytics over generated logs, including malformed lines"):
    val lines = LogGenerator(seed = 99, malformedRate = 0.05).lines(5_000)
    assertAllEnginesAgree(lines, LogAnalytics.job)

  test("a job with a non-trivial monoid (per-key Stats)"):
    val random = Random(8)
    val input  = Vector.fill(4_000)(random.nextInt(50) -> random.nextInt(1_000).toLong)
    val job    = Job[(Int, Long), Int, Stats]("stats-by-key")((k, v) => Iterator.single(k -> Stats.of(v)))
    val result = assertAllEnginesAgree(input, job)
    assertEquals(result.values.map(_.count).sum, 4_000L)

  test("empty input yields an empty result"):
    assertEquals(assertAllEnginesAgree(Vector.empty[String], WordCount.job(Tokenizer())), Map.empty)

  test("fewer records than workers"):
    assertAllEnginesAgree(Vector("a b", "b"), WordCount.job(Tokenizer()))

  test("mappers that emit nothing for some records"):
    assertAllEnginesAgree(Vector.tabulate(1_000)(i => if i % 3 == 0 then "" else s"w${i % 7}"), WordCount.job(Tokenizer()))

  test("engines can be reused for several jobs"):
    Using.resource(FuturesEngine(EngineConfig(parallelism = 2))) { engine =>
      (1 to 5).foreach(i => assertEquals(engine.run(Vector.fill(i)("x"), WordCount.job(Tokenizer())), Right(Map("x" -> i.toLong))))
    }
