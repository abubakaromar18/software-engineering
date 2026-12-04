import { describe, expect, it } from "vitest";
import { findConflicts, isSolved, parseBoard, respectsGivens, toLine, type Board } from "../src/core/board.js";
import { PROPAGATION_LEVELS } from "../src/core/propagation.js";
import { SAMPLE_PUZZLES } from "../src/core/samples.js";
import { countSolutions, hasUniqueSolution, solve } from "../src/core/solver.js";
import { at, boardWith } from "./helpers.js";

const EMPTY: Board = new Array<number>(81).fill(0);

describe("solve", () => {
  it.each(Object.entries(SAMPLE_PUZZLES))("solves the %s sample with a valid, unique solution", (_name, text) => {
    const puzzle = parseBoard(text);
    const result = solve(puzzle);
    expect(result.status).toBe("solved");
    const solution = result.solutions[0] ?? [];
    expect(isSolved(solution)).toBe(true);
    expect(respectsGivens(puzzle, solution)).toBe(true);
    expect(hasUniqueSolution(puzzle)).toBe(true);
  });

  it("finds the known solution of the easy sample", () => {
    const result = solve(parseBoard(SAMPLE_PUZZLES.easy));
    expect(toLine(result.solutions[0] ?? [])).toBe(
      "483921657967345821251876493548132976729564138136798245372689514814253769695417382",
    );
    // Pure propagation solves it: the root is the only node and nothing is guessed.
    expect(result.stats).toMatchObject({ nodes: 1, guesses: 0, backtracks: 0 });
  });

  it("agrees across propagation levels, and stronger propagation explores fewer nodes", () => {
    const puzzle = parseBoard(SAMPLE_PUZZLES.hard);
    const results = PROPAGATION_LEVELS.map((propagation) => solve(puzzle, { propagation }));
    const solutions = results.map((r) => toLine(r.solutions[0] ?? []));
    expect(new Set(solutions).size).toBe(1);
    const nodes = results.map((r) => r.stats.nodes);
    expect(nodes[0]).toBeGreaterThan(nodes[1] ?? 0);
    expect(nodes[1]).toBeGreaterThan(nodes[2] ?? 0);
  });

  it("solves the 17-clue sample in a handful of nodes with full propagation", () => {
    const result = solve(parseBoard(SAMPLE_PUZZLES.minimal));
    expect(result.status).toBe("solved");
    expect(result.stats.nodes).toBeLessThan(20);
  });

  it("fills an empty grid", () => {
    const result = solve(EMPTY);
    expect(isSolved(result.solutions[0] ?? [])).toBe(true);
  });

  it("flags duplicate givens as invalid without searching", () => {
    const result = solve(boardWith({ [at(0, 0)]: 4, [at(0, 5)]: 4 }));
    expect(result.status).toBe("invalid");
    expect(result.conflicts).toEqual([at(0, 0), at(0, 5)]);
    expect(result.stats.nodes).toBe(0);
  });

  it("reports unsolvable puzzles whose givens do not clash directly", () => {
    // Row 1 forces r1c9 = 9, but column 9 already has a 9.
    const givens: Record<number, number> = { [at(1, 8)]: 9 };
    for (let c = 0; c < 8; c++) givens[at(0, c)] = c + 1;
    const result = solve(boardWith(givens));
    expect(result.status).toBe("unsolvable");
    expect(result.solutions).toEqual([]);
  });

  it("reports unsolvable puzzles that only search can refute", () => {
    // Add a given that clashes with nothing on the board but contradicts the unique solution.
    const puzzle = parseBoard(SAMPLE_PUZZLES.hard);
    const solution = solve(puzzle).solutions[0] ?? [];
    const cell = puzzle.indexOf(0);
    const wrong = [1, 2, 3, 4, 5, 6, 7, 8, 9].find((d) => {
      if (d === solution[cell]) return false;
      const candidate = puzzle.slice();
      candidate[cell] = d;
      return findConflicts(candidate).length === 0;
    });
    expect(wrong).toBeDefined();
    puzzle[cell] = wrong ?? 0;

    const result = solve(puzzle);
    expect(result.status).toBe("unsolvable");
    expect(result.stats.backtracks).toBeGreaterThan(0);
  });

  it("collects multiple solutions up to maxSolutions", () => {
    expect(solve(EMPTY, { maxSolutions: 3 }).solutions).toHaveLength(3);
    expect(countSolutions(EMPTY, 5)).toBe(5);
    expect(hasUniqueSolution(EMPTY)).toBe(false);
  });

  it("aborts when the node limit is reached", () => {
    const result = solve(parseBoard(SAMPLE_PUZZLES.minimal), { propagation: "forward-checking", nodeLimit: 100 });
    expect(result.status).toBe("aborted");
    expect(result.stats.nodes).toBe(101);
  });

  it("honours a custom digit order", () => {
    const descending = solve(EMPTY, { digitOrder: (_c, digits) => [...digits].reverse() });
    expect(descending.solutions[0]?.[0]).toBe(9);
  });

  it("emits a backtrack event with the board to restore", () => {
    const backtracks: { cell: number; digit: number; board: Board }[] = [];
    const puzzle = parseBoard(SAMPLE_PUZZLES.hard);
    const result = solve(puzzle, { events: { backtrack: (cell, digit, board) => backtracks.push({ cell, digit, board }) } });
    expect(backtracks.length).toBe(result.stats.backtracks);
    const first = backtracks[0];
    expect(first?.board[first.cell]).toBe(0);
    expect(respectsGivens(puzzle, first?.board ?? [])).toBe(true);
  });

  it("validates its inputs", () => {
    expect(() => solve([1, 2, 3])).toThrow(/81/);
    expect(() => solve(EMPTY, { maxSolutions: 0 })).toThrow(RangeError);
  });
});
