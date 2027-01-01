package mapreduce

import mapreduce.engine.{EngineConfig, EngineKind}

import scala.util.Using

/** A small, honest wall-clock benchmark: warm the JIT up, time several runs
  * per engine, report the median and the speedup over the sequential engine,
  * and check that every engine produced the same result. For rigorous numbers
  * use JMH; this is meant for seeing the trade-offs at a glance.
  */
object Benchmark:
  final case class Measurement(engine: String, medianNanos: Long, speedup: Double)
  final case class Outcome(workload: String, records: Int, measurements: Vector[Measurement])

  /** @return a `Left` if any engine failed or disagreed with the baseline */
  def run[In, K, V](
      workload: String,
      input: Vector[In],
      job: Job[In, K, V],
      config: EngineConfig,
      warmups: Int = 2,
      iterations: Int = 5
  ): Either[String, Outcome] =
    val timed = EngineKind.values.toVector.map { kind =>
      Using.resource(kind.create(config)) { engine =>
        (1 to warmups).foreach(_ => engine.run(input, job))
        val runs = Vector.fill(iterations) {
          val start  = System.nanoTime()
          val result = engine.run(input, job)
          (System.nanoTime() - start, result)
        }
        (engine.name, runs)
      }
    }
    val baseline = timed.head._2.head._2
    for
      expected <- baseline.left.map(_.message)
      _ <- timed
             .flatMap((name, runs) => runs.map((_, result) => name -> result))
             .collectFirst {
               case (_, Left(failure))                 => failure.message
               case (name, Right(r)) if r != expected => s"engine '$name' disagreed with the sequential result"
             }
             .toLeft(())
    yield
      val medians = timed.map((name, runs) => name -> median(runs.map(_._1)))
      val base    = medians.head._2.toDouble
      Outcome(workload, input.size, medians.map((name, m) => Measurement(name, m, base / m)))

  def render(outcome: Outcome, parallelism: Int): String =
    s"""${outcome.workload}: ${outcome.records} records, parallelism $parallelism
       |${Table.render(
        Seq("engine", "median", "speedup"),
        outcome.measurements.map(m => Seq(m.engine, Table.millis(m.medianNanos), f"${m.speedup}%.2fx"))
      )}""".stripMargin

  private def median(xs: Vector[Long]): Long = xs.sorted.apply(xs.size / 2)
