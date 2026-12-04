import { describe, expect, it } from "vitest";
import { countGivens, isSolved, parseBoard, respectsGivens } from "../src/core/board.js";
import { generate } from "../src/core/generator.js";
import { mulberry32, shuffled } from "../src/core/random.js";
import { rate } from "../src/core/rating.js";
import { SAMPLE_PUZZLES } from "../src/core/samples.js";
import { hasUniqueSolution } from "../src/core/solver.js";

describe("random", () => {
  it("is deterministic per seed", () => {
    const a = mulberry32(42);
    const b = mulberry32(42);
    const seqA = Array.from({ length: 5 }, a);
    expect(Array.from({ length: 5 }, b)).toEqual(seqA);
    expect(seqA.every((x) => x >= 0 && x < 1)).toBe(true);
  });

  it("shuffles without losing or mutating items", () => {
    const items = [1, 2, 3, 4, 5, 6];
    const out = shuffled(items, mulberry32(7));
    expect([...out].sort()).toEqual(items);
    expect(items).toEqual([1, 2, 3, 4, 5, 6]);
  });
});

describe("generate", () => {
  it.each([1, 2, 3, 2026])("produces a uniquely solvable puzzle for seed %i", (seed) => {
    const { puzzle, solution } = generate({ seed });
    expect(isSolved(solution)).toBe(true);
    expect(respectsGivens(puzzle, solution)).toBe(true);
    expect(hasUniqueSolution(puzzle)).toBe(true);
    expect(countGivens(puzzle)).toBeLessThan(40);
  });

  it("is reproducible from its seed", () => {
    expect(generate({ seed: 99 }).puzzle).toEqual(generate({ seed: 99 }).puzzle);
    expect(generate({ seed: 99 }).puzzle).not.toEqual(generate({ seed: 100 }).puzzle);
  });

  it("keeps clue removal rotationally symmetric by default", () => {
    const { puzzle } = generate({ seed: 5 });
    puzzle.forEach((v, i) => expect(v === 0).toBe(puzzle[80 - i] === 0));
  });

  it("respects a higher clue target", () => {
    expect(countGivens(generate({ seed: 3, targetGivens: 40, symmetric: false }).puzzle)).toBe(40);
  });

  it("rejects impossible clue targets", () => {
    expect(() => generate({ seed: 1, targetGivens: 16 })).toThrow(RangeError);
    expect(() => generate({ seed: 1, targetGivens: 82 })).toThrow(RangeError);
  });
});

describe("rate", () => {
  it("grades by the weakest technique that solves the puzzle", () => {
    expect(rate(parseBoard(SAMPLE_PUZZLES.easy)).difficulty).toBe("easy");
    expect(rate(parseBoard(SAMPLE_PUZZLES.medium)).difficulty).toBe("expert");
    expect(rate(parseBoard(SAMPLE_PUZZLES.hard)).difficulty).toBe("expert");
    expect(rate(parseBoard(SAMPLE_PUZZLES.minimal))).toMatchObject({ difficulty: "hard", guesses: 4 });
  });

  it("finds medium puzzles among generated ones", () => {
    const ratings = [1, 3].map((seed) => rate(generate({ seed }).puzzle));
    expect(ratings.map((r) => r.difficulty)).toContain("medium");
  });

  it("refuses to rate unsolvable puzzles", () => {
    const bad = parseBoard(SAMPLE_PUZZLES.easy);
    bad[0] = bad[2] ?? 0; // duplicate in row 1
    expect(() => rate(bad)).toThrow(/invalid/);
  });
});
