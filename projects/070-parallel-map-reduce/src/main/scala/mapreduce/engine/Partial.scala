package mapreduce.engine

import mapreduce.{Job, Monoid}

import scala.collection.mutable

/** The per-partition accumulator: Hadoop's "combiner" step.
  *
  * Each partition folds its mapper output into a private hash map, so only
  * one entry per distinct key (not one per emitted pair) crosses the merge
  * boundary. A `Partial` is confined to a single thread at a time and never
  * shared: an engine hands it from the task that built it to the task that
  * merges it, and that hand-off (a future's completion or a fork/join) is the
  * happens-before edge that makes the unsynchronised map safe.
  */
final class Partial[K, V](reducer: Monoid[V]):
  private val acc = mutable.HashMap.empty[K, V]

  def size: Int = acc.size

  def add(key: K, value: V): Unit =
    acc.updateWith(key) {
      case Some(existing) => Some(reducer.combine(existing, value))
      case None           => Some(value)
    }

  /** Runs the job's mapper on one record and folds every pair it emits. */
  def addRecord[In](job: Job[In, K, V], record: In): Unit =
    job.mapper(record).iterator.foreach((key, value) => add(key, value))

  /** Merges two partials and returns the survivor. It folds the smaller map
    * into the larger, which keeps merge cost proportional to the smaller side.
    * Either operand may be mutated, so neither may be used afterwards.
    */
  def merge(other: Partial[K, V]): Partial[K, V] =
    val (larger, smaller) = if size >= other.size then (this, other) else (other, this)
    smaller.acc.foreachEntry(larger.add)
    larger

  def result: Map[K, V] = acc.toMap
