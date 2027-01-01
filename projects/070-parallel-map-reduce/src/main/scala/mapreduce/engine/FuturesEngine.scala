package mapreduce.engine

import mapreduce.{Chunking, Job}

import java.util.concurrent.atomic.{AtomicInteger, AtomicReference}
import java.util.concurrent.{CancellationException, Executors, ThreadFactory, TimeoutException}
import scala.annotation.tailrec
import scala.concurrent.{Await, ExecutionContext, ExecutionContextExecutorService, Future}
import scala.util.control.NonFatal

/** Task-parallel engine built on `Future`s, with the map-reduce phases made
  * explicit:
  *
  *  1. **split**: cut the input into `parallelism × chunksPerWorker` slices;
  *  2. **map + combine**: one future per slice folds it into a `Partial`;
  *  3. **reduce**: merge the partials pairwise as a balanced tree of
  *     `zipWith`s, so merging also runs in parallel and the depth is log₂(slices).
  *
  * Futures cannot be cancelled, so failure handling is cooperative. The first
  * real error (a mapper exception or the job timeout) is recorded in the run's
  * `RunState`. Slices that are still running check that flag between records
  * and stop early, and the job reports the original error, not the
  * `CancellationException`s that follow it.
  */
final class FuturesEngine(config: EngineConfig) extends Engine:
  val name = "futures"

  private val executor: ExecutionContextExecutorService =
    ExecutionContext.fromExecutorService(
      Executors.newFixedThreadPool(config.parallelism, FuturesEngine.daemonThreads("mapreduce-futures"))
    )
  /** Only the slice tasks are submitted to the pool. Merges and the other
    * continuations run on `parasitic`, i.e. on whichever pool thread completed
    * the second input of a merge. They are still parallel, they never queue
    * behind slices, and nothing is submitted after the last slice has started,
    * so closing the engine after a failed run cannot reject a continuation.
    */
  private val continuations = ExecutionContext.parasitic

  protected def execute[In, K, V](input: Seq[In], job: Job[In, K, V]): Partial[K, V] =
    val state = RunState()
    try Await.result(launch(input, job, state), config.timeout)
    catch
      case timeout: TimeoutException =>
        state.fail(timeout) // stop slices that are still running
        throw timeout

  /** Non-blocking entry point for callers that compose futures themselves.
    * Unlike `run`, the job timeout is not applied here. */
  def runAsync[In, K, V](input: Seq[In], job: Job[In, K, V]): Future[Map[K, V]] =
    launch(input, job, RunState()).map(_.result)(using continuations)

  private def launch[In, K, V](input: Seq[In], job: Job[In, K, V], state: RunState): Future[Partial[K, V]] =
    val slices = Chunking.split(input.toVector, config.parallelism * config.chunksPerWorker)
    if slices.isEmpty then Future.successful(Partial[K, V](job.reducer))
    else
      val partials = slices.map(slice => Future(mapSlice(slice, job, state))(using executor))
      reduceTree(partials)(_ merge _).recoverWith { case e =>
        Future.failed(state.firstFailure.getOrElse(e))
      }(using continuations)

  private def mapSlice[In, K, V](slice: IndexedSeq[In], job: Job[In, K, V], state: RunState): Partial[K, V] =
    val partial = Partial[K, V](job.reducer)
    val records = slice.iterator
    try
      while records.hasNext do
        if state.failed then throw CancellationException(s"job '${job.name}' aborted")
        partial.addRecord(job, records.next())
      partial
    catch
      case NonFatal(e) =>
        if !e.isInstanceOf[CancellationException] then state.fail(e)
        throw e

  /** Pairwise merge: [a b c d e] → [ab cd e] → [abcd e] → [abcde]. */
  @tailrec
  private def reduceTree[A](level: Vector[Future[A]])(merge: (A, A) => A): Future[A] =
    if level.sizeIs == 1 then level.head
    else
      reduceTree(
        level
          .grouped(2)
          .map {
            case Vector(left, right) => left.zipWith(right)(merge)(using continuations)
            case single              => single.head
          }
          .toVector
      )(merge)

  override def close(): Unit = executor.shutdown()

/** Per-run failure flag, shared by that run's slices. */
private final class RunState:
  private val failure = AtomicReference[Throwable]()

  /** Records `e` if it is the first failure; later ones are ignored. */
  def fail(e: Throwable): Unit = failure.compareAndSet(null, e)
  def failed: Boolean = failure.get != null
  def firstFailure: Option[Throwable] = Option(failure.get)

object FuturesEngine:
  /** Daemon threads with readable names, so a forgotten engine cannot keep
    * the JVM alive and thread dumps show which pool a thread belongs to. */
  private def daemonThreads(prefix: String): ThreadFactory =
    val counter = AtomicInteger()
    runnable =>
      val thread = Thread(runnable, s"$prefix-${counter.incrementAndGet()}")
      thread.setDaemon(true)
      thread
