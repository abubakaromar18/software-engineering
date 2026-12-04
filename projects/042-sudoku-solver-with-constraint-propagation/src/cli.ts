#!/usr/bin/env node
import { readFileSync } from "node:fs";
import { run } from "./cli-run.js";

process.exitCode = run(process.argv.slice(2), {
  out: (line) => console.log(line),
  err: (line) => console.error(line),
  readFile: (path) => readFileSync(path, "utf8"),
  now: () => performance.now(),
});
