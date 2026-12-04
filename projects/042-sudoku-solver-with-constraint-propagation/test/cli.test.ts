import { describe, expect, it } from "vitest";
import { run, type CliIO } from "../src/cli-run.js";
import { SAMPLE_PUZZLES } from "../src/core/samples.js";

function cli(args: string[], files: Record<string, string> = {}) {
  const out: string[] = [];
  const err: string[] = [];
  const io: CliIO = {
    out: (l) => out.push(l),
    err: (l) => err.push(l),
    readFile: (path) => {
      const text = files[path];
      if (text === undefined) throw new Error(`ENOENT: ${path}`);
      return text;
    },
    now: () => 0,
  };
  const code = run(args, io);
  return { code, out: out.join("\n"), err: err.join("\n") };
}

describe("cli", () => {
  it("solves a puzzle given inline", () => {
    const r = cli(["solve", SAMPLE_PUZZLES.easy]);
    expect(r.code).toBe(0);
    expect(r.out).toContain("483921657967345821251876493548132976729564138136798245372689514814253769695417382");
    expect(r.out).toMatch(/nodes 1 \| guesses 0/);
  });

  it("reads puzzles from files and samples, and checks uniqueness", () => {
    expect(cli(["solve", "--file", "p.txt", "--count"], { "p.txt": SAMPLE_PUZZLES.hard }).out).toContain("solution is unique");
    expect(cli(["solve", "--sample", "minimal", "--level", "naked-singles"]).code).toBe(0);
  });

  it("reports invalid and unsolvable puzzles with exit code 1", () => {
    const dup = `11${".".repeat(79)}`;
    expect(cli(["solve", dup])).toMatchObject({ code: 1, err: expect.stringMatching(/duplicate digits/) });
    const unsolvable = `12345678.........9${".".repeat(63)}`;
    expect(cli(["solve", unsolvable])).toMatchObject({ code: 1, err: expect.stringMatching(/no solution/) });
    expect(cli(["solve", "--file", "missing.txt"])).toMatchObject({ code: 1, err: expect.stringMatching(/ENOENT/) });
  });

  it("rates puzzles", () => {
    expect(cli(["rate", "--sample", "easy"]).out).toMatch(/^easy:/);
  });

  it("generates reproducibly from a seed", () => {
    const a = cli(["generate", "--seed", "7"]);
    expect(a.code).toBe(0);
    expect(a.out).toMatch(/seed 7 \| givens \d+ \| (easy|medium|hard|expert)/);
    expect(cli(["generate", "--seed", "7"]).out).toBe(a.out);
  });

  it("benchmarks the samples", () => {
    const r = cli(["bench", "--level", "full"]);
    expect(r.code).toBe(0);
    expect(r.out.split("\n")).toHaveLength(1 + Object.keys(SAMPLE_PUZZLES).length);
  });

  it("returns 2 with usage on bad invocations", () => {
    expect(cli([]).code).toBe(2);
    expect(cli(["--help"]).code).toBe(0);
    for (const args of [["frobnicate"], ["solve"], ["solve", "--level", "magic", SAMPLE_PUZZLES.easy], ["solve", "--bogus"], ["generate", "--seed", "x"], ["solve", "--sample", "nope"]]) {
      const r = cli(args);
      expect(r.code, args.join(" ")).toBe(2);
      expect(r.err).toContain("Usage:");
    }
  });
});
