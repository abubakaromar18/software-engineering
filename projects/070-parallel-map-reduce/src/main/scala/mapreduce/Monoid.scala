package mapreduce

/** An associative binary operation with an identity element.
  *
  * This is the whole contract a reducer has to satisfy for map-reduce to be
  * safely parallel: because `combine` is associative and `empty` is neutral,
  * partial results computed over *any* partitioning of the input can be merged
  * in *any* grouping and still equal the sequential fold.
  *
  * The engines in this project additionally assume `combine` is commutative:
  * they merge hash-map partials by folding the smaller map into the larger, so
  * the order in which two values for the same key meet is not the input order.
  * Every instance shipped here (counts, sums, min/max statistics) satisfies
  * that. `MonoidLawsSuite` checks the laws for each of them.
  */
trait Monoid[A]:
  def empty: A
  def combine(x: A, y: A): A

object Monoid:
  def apply[A](using m: Monoid[A]): Monoid[A] = m

  /** Builds an instance from an identity element and a combining function. */
  def instance[A](zero: A)(f: (A, A) => A): Monoid[A] = new Monoid[A]:
    val empty: A                  = zero
    def combine(x: A, y: A): A    = f(x, y)

  given Monoid[Long] = instance(0L)(_ + _)
  given Monoid[Int]  = instance(0)(_ + _)
