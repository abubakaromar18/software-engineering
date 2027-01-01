package mapreduce.engine

import mapreduce.Job

/** Single-threaded baseline: one partial over the whole input. It is the
  * reference for correctness and the denominator for benchmark speedups. */
final class SequentialEngine extends Engine:
  val name = "seq"

  protected def execute[In, K, V](input: Seq[In], job: Job[In, K, V]): Partial[K, V] =
    val partial = Partial[K, V](job.reducer)
    input.foreach(partial.addRecord(job, _))
    partial
