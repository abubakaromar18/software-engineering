package mapreduce.cli

import mapreduce.engine.EngineKind

import java.nio.file.Paths

class CliSuite extends munit.FunSuite:
  private def parse(args: String*) = Cli.parse(args.toList, defaultParallelism = 4)

  test("parses wordcount with defaults and overrides"):
    assertEquals(parse("wordcount", "a.txt"), Right(Command.WordCount(List(Paths.get("a.txt")), EngineKind.ParallelCollections, 4, 20, false)))
    assertEquals(
      parse("wordcount", "--engine", "futures", "a.txt", "--top", "3", "--keep-stopwords", "b.txt", "--parallelism", "8"),
      Right(Command.WordCount(List(Paths.get("a.txt"), Paths.get("b.txt")), EngineKind.Futures, 8, 3, true))
    )

  test("parses logs, generate-logs, bench and help"):
    assertEquals(parse("logs", "x.log"), Right(Command.Logs(List(Paths.get("x.log")), EngineKind.ParallelCollections, 4, 10)))
    assertEquals(parse("generate-logs", "out.log", "--lines", "10", "--seed", "-3"), Right(Command.GenerateLogs(Paths.get("out.log"), 10, -3L)))
    assertEquals(parse("generate-logs", "out.log", "--lines", "10", "--seed", "3"), Right(Command.GenerateLogs(Paths.get("out.log"), 10, 3L)))
    assertEquals(parse("bench", "--lines", "5"), Right(Command.Bench(5, 4)))
    assertEquals(parse(), Right(Command.Help))
    assertEquals(parse("--help"), Right(Command.Help))

  test("reports invalid input precisely"):
    val cases = List(
      List("frobnicate")                                  -> "unknown command 'frobnicate'",
      List("wordcount")                                   -> "at least one input file is required",
      List("wordcount", "a", "--top", "0")                -> "--top must be an integer >= 1, got '0'",
      List("wordcount", "a", "--top", "x")                -> "--top must be an integer >= 1, got 'x'",
      List("wordcount", "a", "--engine", "spark")         -> "unknown engine 'spark'",
      List("wordcount", "a", "--top", "1", "--top", "2")  -> "given more than once",
      List("logs", "a", "--keep-stopwords")               -> "unknown option(s): --keep-stopwords",
      List("logs", "a", "--lines", "3")                   -> "unknown option(s): --lines",
      List("generate-logs")                               -> "exactly one output path",
      List("bench", "extra")                              -> "no positional arguments",
      List("wordcount", "a", "--top")                     -> "option --top needs a value"
    )
    cases.foreach((args, expected) => assert(parse(args*).left.exists(_.contains(expected)), s"$args → ${parse(args*)}"))
