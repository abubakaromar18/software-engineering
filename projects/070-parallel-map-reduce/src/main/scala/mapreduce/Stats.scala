package mapreduce

/** Summary statistics that can be merged exactly across partitions.
  *
  * Only *decomposable* aggregates belong here: count, sum, min and max can be
  * combined from partials without loss, and the mean is derived at the end.
  * Percentiles are deliberately absent, because an exact median cannot be
  * built from two partial medians. That would need a sketch (t-digest, HDR
  * histogram), which is a possible extension rather than a hidden approximation.
  *
  * Values are integral (milliseconds, bytes) so `sum` is exact and the monoid
  * is truly associative; floating-point sums are not.
  */
final case class Stats(count: Long, sum: Long, min: Long, max: Long):
  def mean: Option[Double] = Option.when(count > 0)(sum.toDouble / count)

object Stats:
  /** Identity element: min/max start at the opposite extremes. */
  val empty: Stats = Stats(0, 0, Long.MaxValue, Long.MinValue)

  def of(value: Long): Stats = Stats(1, value, value, value)

  given Monoid[Stats] = Monoid.instance(empty) { (a, b) =>
    Stats(a.count + b.count, a.sum + b.sum, a.min min b.min, a.max max b.max)
  }
