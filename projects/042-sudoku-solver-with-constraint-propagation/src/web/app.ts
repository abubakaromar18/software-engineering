/**
 * Browser entry point: renders the grid and wires controls to PuzzleSession.
 * All decisions live in the session and solver core; this file only handles
 * DOM events, rendering and animation timing.
 */
import { parseBoard, toLine } from "../core/board.js";
import { generate } from "../core/generator.js";
import { PROPAGATION_LEVELS, type PropagationLevel } from "../core/propagation.js";
import { rate } from "../core/rating.js";
import { SAMPLE_PUZZLES } from "../core/samples.js";
import { cellName, CELL_COUNT, colOf, rowOf } from "../core/topology.js";
import { PuzzleSession, type Trace } from "./session.js";

const $ = <T extends HTMLElement>(id: string): T => {
  const el = document.getElementById(id);
  if (!el) throw new Error(`missing element #${id}`);
  return el as T;
};

const gridEl = $<HTMLDivElement>("grid");
const statusEl = $<HTMLParagraphElement>("status");
const statsEl = $<HTMLElement>("stats");
const levelEl = $<HTMLSelectElement>("level");
const speedEl = $<HTMLInputElement>("speed");
const importEl = $<HTMLTextAreaElement>("import");

let session = new PuzzleSession(parseBoard(SAMPLE_PUZZLES.easy));
let animation: number | undefined;
const inputs: HTMLInputElement[] = [];

function buildGrid(): void {
  for (let cell = 0; cell < CELL_COUNT; cell++) {
    const input = document.createElement("input");
    input.inputMode = "numeric";
    input.maxLength = 1;
    input.autocomplete = "off";
    input.setAttribute("aria-label", cellName(cell));
    input.className = "cell";
    if (colOf(cell) % 3 === 2 && colOf(cell) !== 8) input.classList.add("box-right");
    if (rowOf(cell) % 3 === 2 && rowOf(cell) !== 8) input.classList.add("box-bottom");
    input.addEventListener("input", () => onEntry(cell, input.value));
    input.addEventListener("keydown", (e) => moveFocus(cell, e));
    inputs.push(input);
    gridEl.append(input);
  }
}

function onEntry(cell: number, raw: string): void {
  stopAnimation();
  const digit = /^[1-9]$/.test(raw.slice(-1)) ? Number(raw.slice(-1)) : 0;
  session.setCell(cell, digit);
  render();
  setStatus(session.isSolved() ? "Solved - well done!" : "");
}

function moveFocus(cell: number, e: KeyboardEvent): void {
  const delta: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -9, ArrowDown: 9 };
  const step = delta[e.key];
  if (step === undefined) return;
  e.preventDefault();
  inputs[(cell + step + CELL_COUNT) % CELL_COUNT]?.focus();
}

function render(highlight?: number, reason?: string): void {
  const conflicts = new Set(session.conflicts());
  session.board.forEach((v, cell) => {
    const input = inputs[cell];
    if (!input) return;
    input.value = v === 0 ? "" : String(v);
    input.readOnly = session.isGiven(cell);
    input.classList.toggle("given", session.isGiven(cell));
    input.classList.toggle("conflict", conflicts.has(cell));
    input.classList.toggle("highlight", cell === highlight);
    input.dataset["reason"] = cell === highlight && reason ? reason : "";
  });
}

function setStatus(text: string): void {
  statusEl.textContent = text;
}

function showStats(trace: Trace, ms: number): void {
  const s = trace.stats;
  statsEl.textContent =
    `${trace.status} in ${ms.toFixed(1)} ms - nodes ${s.nodes}, guesses ${s.guesses}, ` +
    `backtracks ${s.backtracks}, placements ${s.placements}, eliminations ${s.eliminations}`;
}

function load(board: number[], label: string): void {
  stopAnimation();
  session = new PuzzleSession(board);
  render();
  statsEl.textContent = "";
  try {
    const r = rate(board);
    setStatus(`${label}: ${r.difficulty} (${r.explanation}).`);
  } catch {
    setStatus(`${label}: loaded.`);
  }
}

function currentLevel(): PropagationLevel {
  const value = levelEl.value as PropagationLevel;
  return PROPAGATION_LEVELS.includes(value) ? value : "full";
}

function solveNow(): void {
  stopAnimation();
  const started = performance.now();
  const trace = session.trace(currentLevel(), 0);
  showStats(trace, performance.now() - started);
  if (!trace.solution) return setStatus(`No solution (${trace.status}).`);
  trace.solution.forEach((d, cell) => !session.isGiven(cell) && session.setCell(cell, d));
  render();
  setStatus("Solved.");
}

function animate(): void {
  stopAnimation();
  session.reset();
  render();
  const started = performance.now();
  const trace = session.trace(currentLevel());
  showStats(trace, performance.now() - started);
  let i = 0;
  const tick = (): void => {
    const step = trace.steps[i++];
    if (!step) {
      animation = undefined;
      if (trace.solution) trace.solution.forEach((d, c) => !session.isGiven(c) && session.setCell(c, d));
      render();
      return setStatus(trace.truncated ? "Solved (animation shortened)." : trace.solution ? "Solved." : `No solution (${trace.status}).`);
    }
    if (step.kind === "place") {
      session.setCell(step.cell, step.digit);
      render(step.cell, step.reason);
      setStatus(`${cellName(step.cell)} = ${step.digit} (${step.reason})`);
    } else {
      step.board.forEach((d, c) => !session.isGiven(c) && session.setCell(c, d));
      render(step.cell, "backtrack");
      setStatus(`backtrack: ${cellName(step.cell)} != ${step.digit}`);
    }
    animation = window.setTimeout(tick, 1000 / Number(speedEl.value));
  };
  tick();
}

function stopAnimation(): void {
  if (animation !== undefined) window.clearTimeout(animation);
  animation = undefined;
}

function hint(): void {
  stopAnimation();
  const h = session.hint();
  if (h.kind === "none") return setStatus(h.message);
  session.setCell(h.cell, h.digit);
  render(h.cell, h.kind === "deduced" ? h.reason : "solution");
  setStatus(
    h.kind === "deduced"
      ? `${cellName(h.cell)} must be ${h.digit} (${h.reason.replace("-", " ")}).`
      : `${cellName(h.cell)} is ${h.digit} - no single follows by logic alone here.`,
  );
}

function wireControls(): void {
  for (const level of PROPAGATION_LEVELS) levelEl.add(new Option(level, level, level === "full", level === "full"));
  for (const name of Object.keys(SAMPLE_PUZZLES)) {
    $<HTMLSelectElement>("sample").add(new Option(name, name));
  }
  $("sample").addEventListener("change", (e) => {
    const name = (e.target as HTMLSelectElement).value as keyof typeof SAMPLE_PUZZLES;
    if (name in SAMPLE_PUZZLES) load(parseBoard(SAMPLE_PUZZLES[name]), `Sample "${name}"`);
  });
  $("solve").addEventListener("click", solveNow);
  $("animate").addEventListener("click", animate);
  $("hint").addEventListener("click", hint);
  $("reset").addEventListener("click", () => {
    stopAnimation();
    session.reset();
    render();
    setStatus("Entries cleared.");
  });
  $("generate").addEventListener("click", () => {
    const seed = Math.floor(Math.random() * 2 ** 31);
    $<HTMLSelectElement>("sample").value = "";
    load(generate({ seed }).puzzle.slice(), `Generated (seed ${seed})`);
  });
  $("load").addEventListener("click", () => {
    try {
      load(parseBoard(importEl.value), "Imported puzzle");
      $<HTMLSelectElement>("sample").value = "";
    } catch (err) {
      setStatus(err instanceof Error ? err.message : String(err));
    }
  });
  $("export").addEventListener("click", () => {
    importEl.value = toLine(session.board);
  });
}

buildGrid();
wireControls();
load(parseBoard(SAMPLE_PUZZLES.easy), 'Sample "easy"');
