package mapreduce.engine

import mapreduce.{Job, JobFailure}

import java.util.concurrent.{CompletionException, ExecutionException}
import scala.concurrent.duration.*
import scala.util.control.NonFatal

/** Executes map-reduce jobs. Implementations differ only in how they split
  * the input and schedule work; all of them must return exactly the map a
  * sequential fold would produce. `EngineEquivalenceSuite` checks this.
  *
  * Engines own their thread pools, so they are `AutoCloseable`: create one per
  * run (or per application) and close it when done.
  */
trait Engine extends AutoCloseable:
  def name: String

  /** Runs `job` over `input`. Failures are returned as values, never thrown:
    * a mapper exception, a timeout or a rejected task becomes a `JobFailure`
    * holding the root cause. */
  final def run[In, K, V](input: Seq[In], job: Job[In, K, V]): Either[JobFailure, Map[K, V]] =
    try Right(execute(input, job).result)
    catch case NonFatal(e) => Left(JobFailure(job.name, name, Engine.rootCause(e)))

  /** Does the work and may throw; `run` turns exceptions into values. */
  protected def execute[In, K, V](input: Seq[In], job: Job[In, K, V]): Partial[K, V]

  def close(): Unit = ()

object Engine:
  /** Strips the wrappers that executors add around the real exception. */
  private[engine] def rootCause(e: Throwable): Throwable = e match
    case w @ (_: ExecutionException | _: CompletionException) if w.getCause != null => rootCause(w.getCause)
    case other                                                                      => other

/** Tuning knobs shared by the parallel engines.
  *
  * @param parallelism     worker threads (the size of the pool each engine owns)
  * @param chunksPerWorker input splits per worker for the futures engine. More
  *                        than one split per thread evens out skewed partitions
  *                        at the cost of more partial maps to merge.
  * @param timeout         upper bound on a whole job for the futures engine
  */
final case class EngineConfig(
    parallelism: Int = Runtime.getRuntime.availableProcessors,
    chunksPerWorker: Int = 4,
    timeout: FiniteDuration = 5.minutes
):
  require(parallelism >= 1, s"parallelism must be positive, got $parallelism")
  require(chunksPerWorker >= 1, s"chunksPerWorker must be positive, got $chunksPerWorker")
  require(timeout > Duration.Zero, s"timeout must be positive, got $timeout")

/** The available execution strategies, selectable by CLI label. */
enum EngineKind(val label: String):
  case Sequential          extends EngineKind("seq")
  case ParallelCollections extends EngineKind("par")
  case Futures             extends EngineKind("futures")

  def create(config: EngineConfig): Engine = this match
    case Sequential          => SequentialEngine()
    case ParallelCollections => ParallelCollectionsEngine(config.parallelism)
    case Futures             => FuturesEngine(config)

object EngineKind:
  def parse(label: String): Either[String, EngineKind] =
    values
      .find(_.label == label)
      .toRight(s"unknown engine '$label' (expected one of: ${values.map(_.label).mkString(", ")})")
