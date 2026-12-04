import { describe, expect, it } from "vitest";
import { isSolved, parseBoard } from "../src/core/board.js";
import { SAMPLE_PUZZLES } from "../src/core/samples.js";
import { solve } from "../src/core/solver.js";
import { PuzzleSession } from "../src/web/session.js";
import { at } from "./helpers.js";

const easy = (): PuzzleSession => new PuzzleSession(parseBoard(SAMPLE_PUZZLES.easy));

describe("PuzzleSession", () => {
  it("keeps givens read-only and tracks entries", () => {
    const s = easy();
    expect(s.isGiven(at(0, 2))).toBe(true);
    expect(() => s.setCell(at(0, 2), 1)).toThrow(/given/);
    s.setCell(at(0, 0), 4);
    expect(s.board[at(0, 0)]).toBe(4);
    expect(s.givenBoard()[at(0, 0)]).toBe(0);
    s.reset();
    expect(s.board[at(0, 0)]).toBe(0);
  });

  it("validates cell and digit arguments", () => {
    const s = easy();
    expect(() => s.setCell(81, 1)).toThrow(RangeError);
    expect(() => s.setCell(0, 10)).toThrow(RangeError);
    expect(() => new PuzzleSession([1, 2])).toThrow(RangeError);
  });

  it("highlights conflicts introduced by the player", () => {
    const s = easy();
    s.setCell(at(0, 0), 3); // r1c3 is a given 3
    expect(s.conflicts()).toEqual([at(0, 0), at(0, 2)]);
  });

  it("traces a replayable solve that ends in the solution", () => {
    const s = new PuzzleSession(parseBoard(SAMPLE_PUZZLES.hard));
    const trace = s.trace("full");
    expect(trace.status).toBe("solved");
    expect(trace.truncated).toBe(false);

    // Replaying the steps on a scratch board must land on the reported solution.
    const board = s.givenBoard();
    for (const step of trace.steps) {
      if (step.kind === "place") board[step.cell] = step.digit;
      else step.board.forEach((d, i) => (board[i] = d));
    }
    expect(board).toEqual(trace.solution);
    expect(trace.steps.some((st) => st.kind === "backtrack")).toBe(true);
    expect(trace.steps.some((st) => st.kind === "place" && st.reason === "hidden-single")).toBe(true);
  });

  it("truncates long traces but still reports the solution", () => {
    const trace = new PuzzleSession(parseBoard(SAMPLE_PUZZLES.hard)).trace("full", 10);
    expect(trace.steps).toHaveLength(10);
    expect(trace.truncated).toBe(true);
    expect(isSolved(trace.solution ?? [])).toBe(true);
  });

  it("hints a logically deduced cell with its reason", () => {
    const s = easy();
    const hint = s.hint();
    expect(hint.kind).toBe("deduced");
    if (hint.kind !== "deduced") return;
    expect(s.board[hint.cell]).toBe(0);
    expect(solve(s.board).solutions[0]?.[hint.cell]).toBe(hint.digit);
  });

  it("falls back to revealing a solution cell when only guessing helps", () => {
    const s = new PuzzleSession(new Array<number>(81).fill(0));
    expect(s.hint()).toMatchObject({ kind: "from-solution", cell: 0 });
  });

  it("explains why no hint is available", () => {
    const s = easy();
    s.setCell(at(0, 0), 3);
    expect(s.hint()).toMatchObject({ kind: "none", message: expect.stringMatching(/conflict/) });

    s.setCell(at(0, 0), 5); // no clash, but wrong (the solution has 4 here)
    expect(s.hint()).toMatchObject({ kind: "none", message: expect.stringMatching(/wrong/) });

    const solved = new PuzzleSession(solve(parseBoard(SAMPLE_PUZZLES.easy)).solutions[0] ?? []);
    expect(solved.isSolved()).toBe(true);
    expect(solved.hint()).toMatchObject({ kind: "none", message: expect.stringMatching(/already solved/) });
  });
});
