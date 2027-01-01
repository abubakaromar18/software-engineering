package mapreduce.wordcount

import mapreduce.Job

import java.util.Locale
import java.util.regex.Pattern

/** Splits text into normalised words.
  *
  * Words are maximal runs of Unicode letters, digits and apostrophes,
  * lower-cased with `Locale.ROOT` so results do not depend on the JVM's
  * default locale. Leading and trailing apostrophes are trimmed (`'tis` →
  * `tis`, `dogs'` → `dogs`) but inner ones survive (`don't`).
  */
final case class Tokenizer(minLength: Int = 1, stopWords: Set[String] = Set.empty):
  require(minLength >= 1, s"minLength must be positive, got $minLength")

  def tokens(line: String): Iterator[String] =
    Tokenizer.Separator
      .split(line.replace('’', '\'').toLowerCase(Locale.ROOT))
      .iterator
      .map(Tokenizer.trimApostrophes)
      .filter(word => word.length >= minLength && !stopWords.contains(word))

object Tokenizer:
  private val Separator = Pattern.compile("[^\\p{L}\\p{N}']+")

  private def trimApostrophes(word: String): String =
    val start = word.indexWhere(_ != '\'')
    if start < 0 then "" else word.substring(start, word.lastIndexWhere(_ != '\'') + 1)

  /** A small English stop-word list: words too common to be interesting. */
  val EnglishStopWords: Set[String] = Set(
    "a", "an", "and", "are", "as", "at", "be", "but", "by", "for", "from", "has", "have", "he",
    "her", "his", "i", "in", "is", "it", "its", "of", "on", "or", "she", "so", "that", "the",
    "their", "them", "they", "this", "to", "was", "we", "were", "which", "will", "with", "you"
  )

/** The canonical map-reduce example: every word maps to `(word, 1)` and the
  * counts are summed per word. */
object WordCount:
  def job(tokenizer: Tokenizer): Job[String, String, Long] =
    Job("word-count")(line => tokenizer.tokens(line).map(word => word -> 1L))
