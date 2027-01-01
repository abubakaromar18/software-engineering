package mapreduce

/** Renders plain-text tables for the CLI and the benchmark. */
object Table:

  /** Left-aligns the first column and right-aligns the rest (the numbers). */
  def render(headers: Seq[String], rows: Seq[Seq[String]]): String =
    val all    = headers +: rows
    val widths = headers.indices.map(i => all.map(r => r.lift(i).fold(0)(_.length)).max)
    def line(cells: Seq[String]): String =
      widths.indices
        .map { i =>
          val cell = cells.lift(i).getOrElse("")
          if i == 0 then cell.padTo(widths(i), ' ') else " " * (widths(i) - cell.length) + cell
        }
        .mkString("  ")
        .stripTrailing()
    val rule = widths.map("-" * _).mkString("  ")
    (line(headers) +: rule +: rows.map(line)).mkString("\n")

  def millis(nanos: Long): String = f"${nanos / 1e6}%.1f ms"
