package mapreduce.engine

import mapreduce.Job

import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.{CountDownLatch, TimeoutException, TimeUnit}
import scala.concurrent.duration.*
import scala.concurrent.{ExecutionContext, Future}
import scala.util.Using

class FailureHandlingSuite extends munit.FunSuite:
  private final class Boom(msg: String) extends RuntimeException(msg)

  private def failingOn(bad: Int): Job[Int, Int, Long] =
    Job("fragile")(n => if n == bad then throw Boom(s"bad record $n") else Iterator.single((n % 10) -> 1L))

  test("every engine reports a mapper exception as a JobFailure with the root cause"):
    EngineKind.values.foreach { kind =>
      Using.resource(kind.create(EngineConfig(parallelism = 3))) { engine =>
        engine.run(Vector.range(0, 10_000), failingOn(7_777)) match
          case Left(failure) =>
            assertEquals(failure.job, "fragile")
            assertEquals(failure.engine, kind.label)
            assert(failure.cause.isInstanceOf[Boom], s"${kind.label}: got ${failure.cause}")
            assert(failure.message.contains("bad record 7777"), failure.message)
          case Right(result) => fail(s"${kind.label} should have failed, got $result")
      }
    }

  test("futures engine: remaining slices stop early after the first failure"):
    val processed = AtomicInteger()
    val job = Job[Int, Int, Long]("fail-fast") { n =>
      processed.incrementAndGet()
      if n == 0 then throw Boom("first record")
      Thread.sleep(0, 50_000) // make the remaining records slow enough to observe
      Iterator.single(n -> 1L)
    }
    // One slice per worker and the failing record first: the other slice
    // should notice the failure long before finishing its 20k records.
    Using.resource(FuturesEngine(EngineConfig(parallelism = 2, chunksPerWorker = 1))) { engine =>
      val result = engine.run(Vector.range(0, 40_000), job)
      assert(result.left.exists(_.cause.isInstanceOf[Boom]), result.toString)
    }
    assert(processed.get < 40_000, s"processed ${processed.get} records; expected early stop")

  test("futures engine: a job exceeding its timeout fails with TimeoutException"):
    val release = CountDownLatch(1)
    val job = Job[Int, Int, Long]("slow") { n =>
      release.await(5, TimeUnit.SECONDS)
      Iterator.single(n -> 1L)
    }
    Using.resource(FuturesEngine(EngineConfig(parallelism = 2, timeout = 100.millis))) { engine =>
      val result = engine.run(Vector.range(0, 4), job)
      release.countDown()
      assert(result.left.exists(_.cause.isInstanceOf[TimeoutException]), result.toString)
    }

  test("futures engine: runAsync composes without blocking"):
    given ExecutionContext = ExecutionContext.parasitic
    val engine             = FuturesEngine(EngineConfig(parallelism = 2))
    val job                = Job[Int, Int, Long]("parity")(n => Iterator.single((n % 2) -> 1L))
    engine
      .runAsync(Vector.range(0, 1_001), job)
      .map(result => assertEquals(result, Map(0 -> 501L, 1 -> 500L)))
      .andThen(_ => engine.close())

  test("futures engine: runAsync surfaces the first real failure"):
    given ExecutionContext = ExecutionContext.parasitic
    val engine             = FuturesEngine(EngineConfig(parallelism = 2))
    engine
      .runAsync(Vector.range(0, 1_000), failingOn(500))
      .transformWith {
        case scala.util.Failure(e: Boom) => Future.successful(assert(e.getMessage.contains("500")))
        case other                       => Future.successful(fail(s"unexpected outcome $other"))
      }
      .andThen(_ => engine.close())

  test("EngineConfig and EngineKind validate their inputs"):
    intercept[IllegalArgumentException](EngineConfig(parallelism = 0))
    intercept[IllegalArgumentException](EngineConfig(chunksPerWorker = 0))
    intercept[IllegalArgumentException](EngineConfig(timeout = Duration.Zero))
    assertEquals(EngineKind.parse("futures"), Right(EngineKind.Futures))
    assert(EngineKind.parse("spark").left.exists(_.contains("seq, par, futures")))
