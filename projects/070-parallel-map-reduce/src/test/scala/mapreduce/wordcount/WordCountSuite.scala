package mapreduce.wordcount

import mapreduce.engine.SequentialEngine

class WordCountSuite extends munit.FunSuite:

  test("tokens are lower-cased and split on punctuation and whitespace"):
    assertEquals(Tokenizer().tokens("Hello, WORLD!  hello\tworld-wide").toList, List("hello", "world", "hello", "world", "wide"))

  test("inner apostrophes survive, outer ones are trimmed, curly quotes are normalised"):
    assertEquals(Tokenizer().tokens("Don't 'tis the dogs' ' won’t").toList, List("don't", "tis", "the", "dogs", "won't"))

  test("unicode letters and digits are word characters"):
    assertEquals(Tokenizer().tokens("Café naïve 2027 Ωmega").toList, List("café", "naïve", "2027", "ωmega"))

  test("lower-casing does not depend on the default locale"):
    val saved = java.util.Locale.getDefault
    try
      java.util.Locale.setDefault(java.util.Locale.forLanguageTag("tr-TR"))
      assertEquals(Tokenizer().tokens("TITLE").toList, List("title")) // not "tıtle"
    finally java.util.Locale.setDefault(saved)

  test("stop words and short words can be filtered"):
    val tokenizer = Tokenizer(minLength = 3, stopWords = Tokenizer.EnglishStopWords)
    assertEquals(tokenizer.tokens("The cat and an ox sat on the mat").toList, List("cat", "sat", "mat"))

  test("minLength must be positive"):
    intercept[IllegalArgumentException](Tokenizer(minLength = 0))

  test("the job counts words across lines"):
    val lines = Vector("to be or not to be", "", "To BE!")
    assertEquals(
      SequentialEngine().run(lines, WordCount.job(Tokenizer())),
      Right(Map("to" -> 3L, "be" -> 3L, "or" -> 1L, "not" -> 1L))
    )
