import { describe, expect, it } from "vitest";
import {
  assertBoard,
  countGivens,
  findConflicts,
  isSolved,
  parseBoard,
  PuzzleFormatError,
  respectsGivens,
  toGrid,
  toLine,
} from "../src/core/board.js";
import { SAMPLE_PUZZLES } from "../src/core/samples.js";
import { at, boardWith } from "./helpers.js";

const SOLVED = "483921657967345821251876493548132976729564138136798245372689514814253769695417382";

describe("parseBoard", () => {
  it("accepts the compact line format with . and 0", () => {
    const board = parseBoard(SAMPLE_PUZZLES.medium);
    expect(board).toHaveLength(81);
    expect(board[0]).toBe(4);
    expect(board[1]).toBe(0);
    expect(parseBoard("0".repeat(81)).every((v) => v === 0)).toBe(true);
  });

  it("round-trips through the pretty grid format", () => {
    const board = parseBoard(SAMPLE_PUZZLES.hard);
    expect(parseBoard(toGrid(board))).toEqual(board);
    expect(toLine(board)).toBe(SAMPLE_PUZZLES.hard);
  });

  it("rejects wrong lengths and stray characters", () => {
    expect(() => parseBoard("123")).toThrow(PuzzleFormatError);
    expect(() => parseBoard("x".repeat(81))).toThrow(/unexpected character/);
  });
});

describe("assertBoard", () => {
  it("rejects malformed values", () => {
    expect(() => assertBoard([1, 2])).toThrow(PuzzleFormatError);
    expect(() => assertBoard(new Array(81).fill(10))).toThrow(/invalid cell value/);
    expect(() => assertBoard(new Array(81).fill(0.5))).toThrow(PuzzleFormatError);
    expect(() => assertBoard(new Array(81).fill(0))).not.toThrow();
  });
});

describe("conflicts and solution checks", () => {
  it("reports every cell involved in a duplicate", () => {
    const board = boardWith({ [at(0, 0)]: 5, [at(0, 8)]: 5, [at(4, 4)]: 5 });
    expect(findConflicts(board)).toEqual([at(0, 0), at(0, 8)]);
  });

  it("detects duplicates within a box", () => {
    expect(findConflicts(boardWith({ [at(0, 0)]: 3, [at(2, 2)]: 3 }))).toEqual([at(0, 0), at(2, 2)]);
  });

  it("recognises a solved grid and its givens", () => {
    const solved = parseBoard(SOLVED);
    expect(isSolved(solved)).toBe(true);
    expect(respectsGivens(parseBoard(SAMPLE_PUZZLES.easy), solved)).toBe(true);
    const broken = solved.slice();
    [broken[0], broken[1]] = [broken[1] ?? 0, broken[0] ?? 0];
    expect(isSolved(broken)).toBe(false);
    expect(countGivens(parseBoard(SAMPLE_PUZZLES.minimal))).toBe(17);
  });
});
