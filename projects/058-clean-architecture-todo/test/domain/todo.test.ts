import { describe, expect, it } from "vitest";
import {
  InvalidTransitionError,
  Title,
  TITLE_MAX_LENGTH,
  Todo,
  todoId,
  ValidationError,
} from "../../src/domain/index.js";
import { day } from "../support/fakes.js";

const now = new Date("2026-12-20T09:00:00.000Z");

function newTodo(dueDate: Date | null = null): Todo {
  return Todo.create({ id: todoId("t1"), title: Title.of("Write report"), createdAt: now, dueDate });
}

describe("Title", () => {
  it("trims and collapses whitespace", () => {
    expect(Title.of("  buy   milk \n").value).toBe("buy milk");
  });

  it("rejects empty and over-long titles", () => {
    expect(() => Title.of("   ")).toThrow(ValidationError);
    expect(() => Title.of("x".repeat(TITLE_MAX_LENGTH + 1))).toThrow(ValidationError);
    expect(Title.of("x".repeat(TITLE_MAX_LENGTH)).value).toHaveLength(TITLE_MAX_LENGTH);
  });

  it("compares by value", () => {
    expect(Title.of("a  b").equals(Title.of("a b"))).toBe(true);
  });
});

describe("Todo", () => {
  it("starts open", () => {
    const todo = newTodo();
    expect(todo.status).toBe("open");
    expect(todo.completedAt).toBeNull();
  });

  it("rejects a due date before the creation day but allows the same day", () => {
    expect(() => newTodo(day("2026-12-19"))).toThrow(ValidationError);
    expect(newTodo(day("2026-12-20")).dueDate).toEqual(day("2026-12-20"));
  });

  it("completes and reopens", () => {
    const todo = newTodo();
    const at = new Date("2026-12-20T10:00:00.000Z");
    todo.complete(at);
    expect(todo.isCompleted).toBe(true);
    expect(todo.completedAt).toEqual(at);
    todo.reopen();
    expect(todo.isCompleted).toBe(false);
    expect(todo.completedAt).toBeNull();
  });

  it("refuses invalid transitions", () => {
    const todo = newTodo();
    expect(() => todo.reopen()).toThrow(InvalidTransitionError);
    todo.complete(now);
    expect(() => todo.complete(now)).toThrow(InvalidTransitionError);
    expect(() => todo.rename(Title.of("new"))).toThrow(InvalidTransitionError);
  });

  it("is overdue only once its due day has fully passed and it is still open", () => {
    const todo = newTodo(day("2026-12-21"));
    expect(todo.isOverdue(new Date("2026-12-21T23:59:59.999Z"))).toBe(false);
    expect(todo.isOverdue(new Date("2026-12-22T00:00:00.000Z"))).toBe(true);
    todo.complete(now);
    expect(todo.isOverdue(new Date("2027-01-01T00:00:00.000Z"))).toBe(false);
    expect(newTodo().isOverdue(new Date("2030-01-01"))).toBe(false);
  });

  it("restores from a snapshot without re-checking creation rules", () => {
    const original = newTodo(day("2026-12-20"));
    const restored = Todo.restore(original.snapshot());
    expect(restored.snapshot()).toEqual(original.snapshot());
  });

  it("rejects inconsistent snapshots", () => {
    const snapshot = { ...newTodo().snapshot(), status: "completed" as const };
    expect(() => Todo.restore(snapshot)).toThrow(ValidationError);
  });

  it("rejects blank ids", () => {
    expect(() => todoId(" ")).toThrow(ValidationError);
  });
});
