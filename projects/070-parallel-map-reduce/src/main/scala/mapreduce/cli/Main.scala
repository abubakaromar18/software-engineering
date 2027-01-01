package mapreduce.cli

import mapreduce.engine.{EngineConfig, EngineKind}
import mapreduce.logs.{LogAnalytics, LogGenerator}
import mapreduce.wordcount.{Tokenizer, WordCount}
import mapreduce.{Benchmark, Job, JobFailure, Ranking, Table}

import java.io.PrintStream
import java.nio.charset.StandardCharsets.UTF_8
import java.nio.file.{Files, Path}
import scala.io.Source
import scala.jdk.CollectionConverters.*
import scala.util.{Try, Using}

/** Entry point. `run` does all the work and returns an exit code, so tests can
  * drive the CLI end to end with captured output streams. */
object Main:
  def main(args: Array[String]): Unit =
    sys.exit(run(args.toList, Console.out, Console.err))

  def run(args: List[String], out: PrintStream, err: PrintStream): Int =
    Cli.parse(args, Runtime.getRuntime.availableProcessors) match
      case Left(problem) =>
        err.println(s"error: $problem\n\n${Cli.Usage}")
        2
      case Right(command) =>
        execute(command, out) match
          case Right(()) => 0
          case Left(problem) =>
            err.println(s"error: $problem")
            1

  private def execute(command: Command, out: PrintStream): Either[String, Unit] = command match
    case Command.Help => Right(out.println(Cli.Usage))

    case Command.WordCount(files, kind, parallelism, top, keepStopWords) =>
      val tokenizer = Tokenizer(stopWords = if keepStopWords then Set.empty else Tokenizer.EnglishStopWords)
      for
        lines  <- readLines(files)
        timed  <- timedRun(kind, parallelism, lines, WordCount.job(tokenizer)).left.map(_.message)
      yield
        val (counts, nanos) = timed
        out.println(s"${counts.values.sum} words, ${counts.size} distinct, ${lines.size} lines " +
          s"(engine ${kind.label}, parallelism $parallelism, ${Table.millis(nanos)})\n")
        out.println(Table.render(Seq("word", "count"), Ranking.top(counts, top).map((w, c) => Seq(w, c.toString))))

    case Command.Logs(files, kind, parallelism, top) =>
      for
        lines <- readLines(files)
        timed <- timedRun(kind, parallelism, lines, LogAnalytics.job).left.map(_.message)
      yield
        val (results, nanos) = timed
        out.println(s"${lines.size} lines analysed (engine ${kind.label}, parallelism $parallelism, ${Table.millis(nanos)})\n")
        out.println(LogAnalytics.render(LogAnalytics.report(results, top)))

    case Command.GenerateLogs(target, count, seed) =>
      Try {
        Option(target.toAbsolutePath.getParent).foreach(Files.createDirectories(_))
        Files.write(target, LogGenerator(seed).lines(count).asJava, UTF_8)
      }.toEither.left
        .map(e => s"cannot write $target: ${e.getMessage}")
        .map(_ => out.println(s"wrote $count lines to $target"))

    case Command.Bench(count, parallelism) =>
      val config = EngineConfig(parallelism = parallelism)
      for
        sample <- Try(Using.resource(Source.fromResource("sample.txt", getClass.getClassLoader))(_.getLines().toVector))
                    .toEither.left.map(e => s"cannot load bundled sample text: ${e.getMessage}")
        corpus  = Vector.fill(count / sample.size.max(1) + 1)(sample).flatten.take(count)
        words  <- Benchmark.run("word count", corpus, WordCount.job(Tokenizer()), config)
        logs   <- Benchmark.run("log analytics", LogGenerator(seed = 7).lines(count), LogAnalytics.job, config)
      yield out.println(Seq(words, logs).map(Benchmark.render(_, parallelism)).mkString("\n\n"))

  private def timedRun[In, K, V](kind: EngineKind, parallelism: Int, input: Vector[In], job: Job[In, K, V]): Either[JobFailure, (Map[K, V], Long)] =
    Using.resource(kind.create(EngineConfig(parallelism = parallelism))) { engine =>
      val start = System.nanoTime()
      engine.run(input, job).map(result => (result, System.nanoTime() - start))
    }

  private def readLines(files: List[Path]): Either[String, Vector[String]] =
    files.foldLeft[Either[String, Vector[String]]](Right(Vector.empty)) { (acc, file) =>
      acc.flatMap { lines =>
        Try(Files.readAllLines(file, UTF_8).asScala).toEither.left
          .map(e => s"cannot read $file: ${e.getClass.getSimpleName}")
          .map(lines ++ _)
      }
    }
