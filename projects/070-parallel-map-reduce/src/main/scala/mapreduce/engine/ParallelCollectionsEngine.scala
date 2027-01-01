package mapreduce.engine

import mapreduce.Job

import java.util.concurrent.ForkJoinPool
import scala.collection.parallel.CollectionConverters.*
import scala.collection.parallel.ForkJoinTaskSupport

/** Data-parallel engine built on Scala parallel collections.
  *
  * `aggregate` does the map-reduce in one call. The splitter recursively halves
  * the input and work-stealing balances the leaves. `seqop` folds each leaf
  * into a fresh `Partial` (the zero argument is by-name, so every leaf gets its
  * own), and `combop` merges sibling partials back up the fork/join tree.
  *
  * The engine runs on its own `ForkJoinPool` rather than the global one, so
  * `parallelism` is honoured and jobs cannot starve unrelated work.
  */
final class ParallelCollectionsEngine(parallelism: Int) extends Engine:
  require(parallelism >= 1, s"parallelism must be positive, got $parallelism")

  val name = "par"

  private val pool        = ForkJoinPool(parallelism)
  private val taskSupport = ForkJoinTaskSupport(pool)

  protected def execute[In, K, V](input: Seq[In], job: Job[In, K, V]): Partial[K, V] =
    // A Vector becomes a ParVector without copying and splits in O(log n).
    val records = input.toVector.par
    records.tasksupport = taskSupport
    records.aggregate(Partial[K, V](job.reducer))(
      (partial, record) =>
        partial.addRecord(job, record)
        partial
      ,
      _ merge _
    )

  override def close(): Unit = pool.shutdown()
