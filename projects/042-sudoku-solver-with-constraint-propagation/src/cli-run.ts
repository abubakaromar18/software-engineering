import { parseArgs, type ParseArgsOptionsConfig } from "node:util";
import { parseBoard, toGrid, toLine, type Board } from "./core/board.js";
import { generate } from "./core/generator.js";
import { PROPAGATION_LEVELS, type PropagationLevel } from "./core/propagation.js";
import { rate } from "./core/rating.js";
import { SAMPLE_PUZZLES } from "./core/samples.js";
import { countSolutions, solve } from "./core/solver.js";

/** Side effects the CLI needs, injected so tests can run it in-process. */
export interface CliIO {
  readonly out: (line: string) => void;
  readonly err: (line: string) => void;
  readonly readFile: (path: string) => string;
  readonly now: () => number;
}

export class UsageError extends Error {
  override readonly name = "UsageError";
}

export const USAGE = `Usage:
  sudoku solve <puzzle | --file PATH | --sample NAME> [--level LEVEL] [--count]
  sudoku rate  <puzzle | --file PATH | --sample NAME>
  sudoku generate [--seed N] [--givens N] [--no-symmetry]
  sudoku bench [--level LEVEL]

A puzzle is 81 characters: digits 1-9, and '.' or '0' for empty cells.
Levels: ${PROPAGATION_LEVELS.join(", ")} (default: full).
Samples: ${Object.keys(SAMPLE_PUZZLES).join(", ")}.`;

/** Runs one CLI invocation and returns the process exit code. */
export function run(argv: readonly string[], io: CliIO): number {
  try {
    const [command, ...rest] = argv;
    switch (command) {
      case "solve":
        return solveCommand(rest, io);
      case "rate":
        return rateCommand(rest, io);
      case "generate":
        return generateCommand(rest, io);
      case "bench":
        return benchCommand(rest, io);
      case undefined:
      case "help":
      case "--help":
      case "-h":
        io.out(USAGE);
        return command === undefined ? 2 : 0;
      default:
        throw new UsageError(`unknown command "${command}"`);
    }
  } catch (err) {
    if (err instanceof UsageError) {
      io.err(`error: ${err.message}\n\n${USAGE}`);
      return 2;
    }
    io.err(`error: ${err instanceof Error ? err.message : String(err)}`);
    return 1;
  }
}

const PUZZLE_OPTIONS = {
  file: { type: "string" },
  sample: { type: "string" },
  level: { type: "string" },
  count: { type: "boolean" },
} as const;

function parse<T extends ParseArgsOptionsConfig>(args: readonly string[], options: T) {
  try {
    return parseArgs({ args: [...args], options, allowPositionals: true, strict: true as const });
  } catch (err) {
    throw new UsageError(err instanceof Error ? err.message : String(err));
  }
}

function readPuzzle(values: { file?: string | undefined; sample?: string | undefined }, positionals: string[], io: CliIO): Board {
  const sources = [values.file, values.sample, positionals[0]].filter((s) => s !== undefined);
  if (sources.length !== 1) throw new UsageError("give exactly one puzzle: an argument, --file or --sample");
  if (values.sample !== undefined) {
    const text = (SAMPLE_PUZZLES as Record<string, string>)[values.sample];
    if (text === undefined) throw new UsageError(`unknown sample "${values.sample}"`);
    return parseBoard(text);
  }
  return parseBoard(values.file !== undefined ? io.readFile(values.file) : (positionals[0] ?? ""));
}

function parseLevel(raw: string | undefined): PropagationLevel {
  if (raw === undefined) return "full";
  if (!(PROPAGATION_LEVELS as readonly string[]).includes(raw)) throw new UsageError(`unknown level "${raw}"`);
  return raw as PropagationLevel;
}

function parseIntOption(raw: string | undefined, name: string, fallback: number): number {
  if (raw === undefined) return fallback;
  const n = Number(raw);
  if (!Number.isInteger(n)) throw new UsageError(`--${name} must be an integer`);
  return n;
}

function solveCommand(args: readonly string[], io: CliIO): number {
  const { values, positionals } = parse(args, PUZZLE_OPTIONS);
  const puzzle = readPuzzle(values, positionals, io);
  const started = io.now();
  const result = solve(puzzle, { propagation: parseLevel(values.level) });
  const ms = io.now() - started;

  if (result.status === "invalid") {
    io.err(`invalid puzzle: duplicate digits at cells ${result.conflicts.join(", ")}`);
    return 1;
  }
  const solution = result.solutions[0];
  if (!solution) {
    io.err(`no solution (${result.status})`);
    return 1;
  }
  io.out(toGrid(solution));
  io.out("");
  io.out(toLine(solution));
  const s = result.stats;
  io.out(`time ${ms.toFixed(2)} ms | nodes ${s.nodes} | guesses ${s.guesses} | backtracks ${s.backtracks} | max depth ${s.maxDepth}`);
  if (values.count) {
    const n = countSolutions(puzzle, 2);
    io.out(n === 1 ? "solution is unique" : "puzzle has multiple solutions");
  }
  return 0;
}

function rateCommand(args: readonly string[], io: CliIO): number {
  const { values, positionals } = parse(args, { file: PUZZLE_OPTIONS.file, sample: PUZZLE_OPTIONS.sample });
  const rating = rate(readPuzzle(values, positionals, io));
  io.out(`${rating.difficulty}: ${rating.explanation}`);
  return 0;
}

function generateCommand(args: readonly string[], io: CliIO): number {
  const { values } = parse(args, {
    seed: { type: "string" },
    givens: { type: "string" },
    "no-symmetry": { type: "boolean" },
  });
  const seed = parseIntOption(values.seed, "seed", Math.floor(io.now()) % 2 ** 31);
  const { puzzle } = generate({
    seed,
    targetGivens: parseIntOption(values.givens, "givens", 26),
    symmetric: !values["no-symmetry"],
  });
  const rating = rate(puzzle);
  io.out(toGrid(puzzle));
  io.out("");
  io.out(toLine(puzzle));
  io.out(`seed ${seed} | givens ${puzzle.filter((v) => v !== 0).length} | ${rating.difficulty} (${rating.explanation})`);
  return 0;
}

/** Solves every sample at one or all levels and prints a comparison table. */
function benchCommand(args: readonly string[], io: CliIO): number {
  const { values } = parse(args, { level: PUZZLE_OPTIONS.level, "node-limit": { type: "string" } });
  const levels = values.level === undefined ? PROPAGATION_LEVELS : [parseLevel(values.level)];
  const nodeLimit = parseIntOption(values["node-limit"], "node-limit", 1_000_000);
  io.out(`${"puzzle".padEnd(8)} ${"level".padEnd(17)} ${"status".padEnd(8)} ${"nodes".padStart(9)} ${"guesses".padStart(9)} ${"ms".padStart(9)}`);
  for (const [name, text] of Object.entries(SAMPLE_PUZZLES)) {
    for (const level of levels) {
      const started = io.now();
      const r = solve(parseBoard(text), { propagation: level, nodeLimit });
      const ms = io.now() - started;
      io.out(
        `${name.padEnd(8)} ${level.padEnd(17)} ${r.status.padEnd(8)} ${String(r.stats.nodes).padStart(9)} ` +
          `${String(r.stats.guesses).padStart(9)} ${ms.toFixed(1).padStart(9)}`,
      );
    }
  }
  return 0;
}
