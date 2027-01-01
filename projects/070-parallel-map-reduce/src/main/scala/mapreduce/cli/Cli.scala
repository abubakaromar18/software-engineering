package mapreduce.cli

import mapreduce.engine.EngineKind

import java.nio.file.{Path, Paths}
import scala.annotation.tailrec

/** A parsed command line. Parsing is pure and separate from execution, so
  * every validation rule is unit-testable without touching files or threads. */
enum Command:
  case WordCount(files: List[Path], engine: EngineKind, parallelism: Int, top: Int, keepStopWords: Boolean)
  case Logs(files: List[Path], engine: EngineKind, parallelism: Int, top: Int)
  case GenerateLogs(out: Path, lines: Int, seed: Long)
  case Bench(lines: Int, parallelism: Int)
  case Help

object Cli:
  val Usage: String =
    """Usage: mapreduce <command> [options]
      |
      |Commands:
      |  wordcount FILE...      Count words and print the most frequent
      |      --engine seq|par|futures   execution engine (default: par)
      |      --parallelism N            worker threads (default: available CPUs)
      |      --top N                    rows to print (default: 20)
      |      --keep-stopwords           do not drop common English words
      |  logs FILE...           Analyse access logs (status, endpoints, hourly)
      |      --engine, --parallelism, --top   as above (default top: 10)
      |  generate-logs OUT      Write a synthetic access log
      |      --lines N (default: 100000)   --seed S (default: 42)
      |  bench                  Compare engines on generated workloads
      |      --lines N (default: 400000)   --parallelism N
      |  help                   Show this message""".stripMargin

  private val Switches = Set("--keep-stopwords")

  private final case class Parsed(options: Map[String, String], switches: Set[String], positional: List[String])

  def parse(args: List[String], defaultParallelism: Int): Either[String, Command] = args match
    case Nil | ("help" | "-h" | "--help") :: _ => Right(Command.Help)
    case command :: rest                         => tokenize(rest, Parsed(Map.empty, Set.empty, Nil)).flatMap(build(command, _, defaultParallelism))

  @tailrec
  private def tokenize(args: List[String], acc: Parsed): Either[String, Parsed] = args match
    case Nil                                          => Right(acc.copy(positional = acc.positional.reverse))
    case switch :: rest if Switches(switch)           => tokenize(rest, acc.copy(switches = acc.switches + switch))
    case key :: value :: rest if key.startsWith("--") && !value.startsWith("--") =>
      if acc.options.contains(key) then Left(s"option $key given more than once")
      else tokenize(rest, acc.copy(options = acc.options + (key -> value)))
    case key :: _ if key.startsWith("--")             => Left(s"option $key needs a value")
    case arg :: rest                                  => tokenize(rest, acc.copy(positional = arg :: acc.positional))

  private def build(command: String, p: Parsed, defaultParallelism: Int): Either[String, Command] =
    command match
      case "wordcount" =>
        for
          _           <- allow(p, Set("--engine", "--parallelism", "--top"), Set("--keep-stopwords"))
          files       <- files(p)
          engine      <- engine(p)
          parallelism <- int(p, "--parallelism", defaultParallelism, min = 1)
          top         <- int(p, "--top", 20, min = 1)
        yield Command.WordCount(files, engine, parallelism, top, p.switches("--keep-stopwords"))
      case "logs" =>
        for
          _           <- allow(p, Set("--engine", "--parallelism", "--top"))
          files       <- files(p)
          engine      <- engine(p)
          parallelism <- int(p, "--parallelism", defaultParallelism, min = 1)
          top         <- int(p, "--top", 10, min = 1)
        yield Command.Logs(files, engine, parallelism, top)
      case "generate-logs" =>
        for
          _     <- allow(p, Set("--lines", "--seed"))
          out   <- p.positional match
                     case single :: Nil => Right(Paths.get(single))
                     case _             => Left("generate-logs needs exactly one output path")
          lines <- int(p, "--lines", 100_000, min = 0)
          seed  <- p.options.get("--seed").fold(Right(42L))(s => s.toLongOption.toRight(s"--seed must be an integer, got '$s'"))
        yield Command.GenerateLogs(out, lines, seed)
      case "bench" =>
        for
          _           <- allow(p, Set("--lines", "--parallelism"))
          _           <- Either.cond(p.positional.isEmpty, (), "bench takes no positional arguments")
          lines       <- int(p, "--lines", 400_000, min = 1)
          parallelism <- int(p, "--parallelism", defaultParallelism, min = 1)
        yield Command.Bench(lines, parallelism)
      case other => Left(s"unknown command '$other'")

  private def allow(p: Parsed, options: Set[String], switches: Set[String] = Set.empty): Either[String, Unit] =
    val unknown = (p.options.keySet -- options) ++ (p.switches -- switches)
    Either.cond(unknown.isEmpty, (), s"unknown option(s): ${unknown.toList.sorted.mkString(", ")}")

  private def files(p: Parsed): Either[String, List[Path]] =
    Either.cond(p.positional.nonEmpty, p.positional.map(Paths.get(_)), "at least one input file is required")

  private def engine(p: Parsed): Either[String, EngineKind] =
    p.options.get("--engine").fold(Right(EngineKind.ParallelCollections))(EngineKind.parse)

  private def int(p: Parsed, key: String, default: Int, min: Int): Either[String, Int] =
    p.options.get(key) match
      case None => Right(default)
      case Some(raw) =>
        raw.toIntOption match
          case Some(n) if n >= min => Right(n)
          case _                   => Left(s"$key must be an integer >= $min, got '$raw'")
