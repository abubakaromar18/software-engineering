ThisBuild / scalaVersion := "3.3.4"
ThisBuild / organization := "dev.portfolio"
ThisBuild / version      := "0.1.0"

lazy val root = (project in file("."))
  .settings(
    name := "parallel-map-reduce",
    scalacOptions ++= Seq("-deprecation", "-feature", "-unchecked", "-Wunused:all"),
    libraryDependencies ++= Seq(
      "org.scala-lang.modules" %% "scala-parallel-collections" % "1.2.0",
      "org.scalameta"          %% "munit"                      % "1.0.0" % Test
    ),
    Compile / mainClass := Some("mapreduce.cli.Main"),
    // Benchmarks and engine tests create their own thread pools; forking keeps
    // them out of the sbt JVM and gives the run a clean heap.
    run / fork  := true,
    Test / fork := true,
    Test / parallelExecution := false
  )
