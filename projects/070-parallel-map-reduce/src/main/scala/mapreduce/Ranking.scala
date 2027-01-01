package mapreduce

import scala.collection.mutable

/** Deterministic top-N selection over reduced results. */
object Ranking:

  /** The `n` entries with the largest values, best first. Ties are broken by
    * key ascending, so the output is identical across engines and runs even
    * though hash-map iteration order is not.
    *
    * Uses a bounded heap: O(m log n) time and O(n) extra space for m entries,
    * instead of sorting all m.
    */
  def top[K, V](results: Map[K, V], n: Int)(using keyOrder: Ordering[K], valueOrder: Ordering[V]): Vector[(K, V)] =
    if n <= 0 then Vector.empty
    else
      // `ranksBefore.compare(a, b) < 0` means a should be listed before b.
      val ranksBefore: Ordering[(K, V)] =
        Ordering.by[(K, V), V](_._2)(using valueOrder).reverse.orElse(Ordering.by[(K, V), K](_._1)(using keyOrder))
      // PriorityQueue keeps its maximum at the head; under `ranksBefore` the
      // maximum is the worst-ranked entry, which is exactly what to evict.
      val heap = mutable.PriorityQueue.empty[(K, V)](using ranksBefore)
      results.foreach { entry =>
        heap.enqueue(entry)
        if heap.size > n then heap.dequeue()
      }
      heap.toVector.sorted(using ranksBefore)
