package mapreduce

/** Splits indexed input into contiguous partitions ("input splits"). */
object Chunking:

  /** Splits `items` into at most `n` contiguous slices whose sizes differ by at
    * most one. Returns no slices for empty input and never returns an empty
    * slice. `Vector.slice` shares structure, so no records are copied.
    */
  def split[A](items: IndexedSeq[A], n: Int): Vector[IndexedSeq[A]] =
    require(n >= 1, s"number of chunks must be positive, got $n")
    if items.isEmpty then Vector.empty
    else
      val chunks = n min items.size
      val base   = items.size / chunks
      val extra  = items.size % chunks // the first `extra` chunks get one more item
      Vector.tabulate(chunks) { i =>
        val start = i * base + (i min extra)
        val size  = base + (if i < extra then 1 else 0)
        items.slice(start, start + size)
      }
