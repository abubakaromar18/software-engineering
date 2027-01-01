package mapreduce.cli

import java.io.{ByteArrayOutputStream, PrintStream}
import java.nio.charset.StandardCharsets.UTF_8
import java.nio.file.{Files, Path}

class MainSuite extends munit.FunSuite:
  private val dir = FunFixture[Path](_ => Files.createTempDirectory("mapreduce-test"), d => d.toFile.listFiles.foreach(_.delete()))

  private def runMain(args: String*): (Int, String, String) =
    val (out, err) = (ByteArrayOutputStream(), ByteArrayOutputStream())
    val code       = Main.run(args.toList, PrintStream(out, true, UTF_8), PrintStream(err, true, UTF_8))
    (code, out.toString(UTF_8), err.toString(UTF_8))

  dir.test("wordcount end to end"): d =>
    val file = Files.writeString(d.resolve("in.txt"), "the cat saw the other cat\nA CAT!\n")
    val (code, out, err) = runMain("wordcount", "--engine", "futures", "--top", "2", file.toString)
    assertEquals((code, err), (0, ""))
    assert(out.contains("5 words, 3 distinct, 2 lines"), out)
    assert(out.linesIterator.exists(_.matches("cat\\s+3")), out)

  dir.test("generate-logs then logs end to end"): d =>
    val log = d.resolve("access.log")
    assertEquals(runMain("generate-logs", log.toString, "--lines", "2000")._1, 0)
    assertEquals(Files.readAllLines(log).size, 2000)
    val (code, out, _) = runMain("logs", "--engine", "seq", "--top", "3", log.toString)
    assertEquals(code, 0)
    assert(out.contains("By status class") && out.contains("Top 3 endpoints") && out.contains("By hour (UTC)"), out)

  test("bench compares all engines and verifies they agree"):
    val (code, out, err) = runMain("bench", "--lines", "2000", "--parallelism", "2")
    assertEquals((code, err), (0, ""))
    Seq("word count: 2000 records", "log analytics: 2000 records", "seq", "par", "futures", "1.00x").foreach(s => assert(out.contains(s), out))

  test("exit codes distinguish usage errors from runtime errors"):
    val (usage, _, usageErr) = runMain("wordcount")
    assertEquals(usage, 2)
    assert(usageErr.contains("Usage:"))
    val (missing, _, missingErr) = runMain("wordcount", "/definitely/not/here.txt")
    assertEquals(missing, 1)
    assert(missingErr.contains("cannot read /definitely/not/here.txt"), missingErr)
