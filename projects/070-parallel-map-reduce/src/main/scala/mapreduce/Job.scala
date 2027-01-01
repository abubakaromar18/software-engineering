package mapreduce

/** A map-reduce job, independent of how it is executed.
  *
  * `mapper` turns one input record into zero or more key/value pairs, and all
  * values that share a key are folded together with `reducer`. A job is a pure
  * description; engines decide the partitioning, the threads and the merge
  * order. That separation is what lets the same job run sequentially, on
  * parallel collections or on futures and be compared for equality.
  */
trait Job[-In, K, V]:
  def name: String
  def mapper(record: In): IterableOnce[(K, V)]
  def reducer: Monoid[V]

object Job:
  /** Creates a job from a mapping function, taking the reducer from the
    * value type's `Monoid` instance. */
  def apply[In, K, V](jobName: String)(f: In => IterableOnce[(K, V)])(using m: Monoid[V]): Job[In, K, V] =
    new Job[In, K, V]:
      val name: String                              = jobName
      def mapper(record: In): IterableOnce[(K, V)]  = f(record)
      val reducer: Monoid[V]                        = m

/** Why a job did not produce a result: the job, the engine and the root cause. */
final case class JobFailure(job: String, engine: String, cause: Throwable):
  def message: String =
    val detail = Option(cause.getMessage).fold("")(m => s": $m")
    s"job '$job' failed on engine '$engine': ${cause.getClass.getSimpleName}$detail"
