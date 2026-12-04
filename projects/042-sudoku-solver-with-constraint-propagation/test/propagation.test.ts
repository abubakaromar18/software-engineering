import { describe, expect, it } from "vitest";
import { emptyStats, Propagator, SearchState, type PlacementReason, type PropagationLevel } from "../src/core/propagation.js";
import { at } from "./helpers.js";

interface Placement {
  cell: number;
  digit: number;
  reason: PlacementReason;
}

function setup(level: PropagationLevel) {
  const placements: Placement[] = [];
  const state = SearchState.empty();
  const propagator = new Propagator(level, emptyStats(), {
    place: (cell, digit, reason) => placements.push({ cell, digit, reason }),
  });
  const give = (cell: number, digit: number): boolean => propagator.assign(state, cell, digit, "given");
  return { state, placements, give };
}

describe("Propagator", () => {
  it("removes a placed digit from all peers (forward checking)", () => {
    const { state, give } = setup("forward-checking");
    expect(give(at(4, 4), 7)).toBe(true);
    expect(state.candidatesOf(at(4, 0))).not.toContain(7);
    expect(state.candidatesOf(at(0, 4))).not.toContain(7);
    expect(state.candidatesOf(at(3, 3))).not.toContain(7);
    expect(state.candidatesOf(at(0, 0))).toContain(7);
  });

  it("places naked singles only at naked-singles level and above", () => {
    for (const [level, expectPlaced] of [
      ["forward-checking", false],
      ["naked-singles", true],
    ] as const) {
      const { state, placements, give } = setup(level);
      for (let c = 0; c < 8; c++) expect(give(at(0, c), c + 1)).toBe(true);
      // r1c9 is down to {9} either way, but only the stronger level commits to it.
      expect(state.candidatesOf(at(0, 8))).toEqual([9]);
      expect(state.placed[at(0, 8)] === 1).toBe(expectPlaced);
      expect(placements.some((p) => p.reason === "naked-single" && p.cell === at(0, 8))).toBe(expectPlaced);
    }
  });

  it("places hidden singles only at the full level", () => {
    // Four 1s leave r1c3 as the only home for 1 in row 1, though it has 9 candidates.
    const givens: [number, number][] = [
      [at(1, 3), 1],
      [at(2, 6), 1],
      [at(4, 0), 1],
      [at(7, 1), 1],
    ];
    for (const level of ["naked-singles", "full"] as const) {
      const { state, placements, give } = setup(level);
      for (const [cell, digit] of givens) expect(give(cell, digit)).toBe(true);
      const hidden = placements.find((p) => p.reason === "hidden-single" && p.cell === at(0, 2));
      if (level === "full") {
        expect(hidden).toEqual({ cell: at(0, 2), digit: 1, reason: "hidden-single" });
        expect(state.candidatesOf(at(0, 2))).toEqual([1]);
      } else {
        expect(hidden).toBeUndefined();
        expect(state.candidatesOf(at(0, 2)).length).toBeGreaterThan(1);
      }
    }
  });

  it("reports a contradiction when a cell runs out of candidates", () => {
    const { give } = setup("naked-singles");
    for (let c = 0; c < 8; c++) give(at(0, c), c + 1);
    // r1c9 must be 9, so a 9 elsewhere in column 9 is a contradiction.
    expect(give(at(5, 8), 9)).toBe(false);
  });

  it("rejects assigning a digit that is no longer a candidate", () => {
    const { give } = setup("full");
    expect(give(at(0, 0), 5)).toBe(true);
    expect(give(at(0, 1), 5)).toBe(false);
  });

  it("treats re-assigning the same placed digit as a no-op", () => {
    const { give, placements } = setup("full");
    expect(give(at(0, 0), 5)).toBe(true);
    const count = placements.length;
    expect(give(at(0, 0), 5)).toBe(true);
    expect(placements).toHaveLength(count);
  });

  it("clones independently", () => {
    const { state, give } = setup("full");
    const copy = state.clone();
    give(at(0, 0), 5);
    expect(copy.placed[at(0, 0)]).toBe(0);
    expect(copy.candidatesOf(at(0, 1))).toContain(5);
  });
});
