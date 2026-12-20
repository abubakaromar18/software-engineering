import { describe, expect, it } from "vitest";
import { TodoNotFoundError } from "../../src/application/index.js";
import { InvalidTransitionError, ValidationError } from "../../src/domain/index.js";
import { day, testApp } from "../support/fakes.js";

describe("AddTodo", () => {
  it("creates, persists and returns a DTO", async () => {
    const { useCases, repository } = testApp();
    const dto = await useCases.add.execute({ title: " Ship it ", dueDate: day("2026-12-24") });

    expect(dto).toMatchObject({ id: "t1", title: "Ship it", status: "open", overdue: false });
    expect(Object.isFrozen(dto)).toBe(true);
    expect((await repository.findAll()).map((t) => t.id)).toEqual(["t1"]);
  });

  it("surfaces domain validation and stores nothing", async () => {
    const { useCases, repository } = testApp();
    await expect(useCases.add.execute({ title: "" })).rejects.toThrow(ValidationError);
    expect(await repository.findAll()).toEqual([]);
  });
});

describe("status changes", () => {
  it("completes using the clock and reopens", async () => {
    const { useCases, clock } = testApp();
    await useCases.add.execute({ title: "a" });
    clock.set("2026-12-20T12:00:00.000Z");

    const done = await useCases.complete.execute({ id: "t1" });
    expect(done.status).toBe("completed");
    expect(done.completedAt).toEqual(new Date("2026-12-20T12:00:00.000Z"));

    const reopened = await useCases.reopen.execute({ id: "t1" });
    expect(reopened.status).toBe("open");
  });

  it("does not save when the entity refuses the transition", async () => {
    const { useCases, repository } = testApp();
    await useCases.add.execute({ title: "a" });
    await expect(useCases.reopen.execute({ id: "t1" })).rejects.toThrow(InvalidTransitionError);
    expect((await repository.findAll())[0]!.status).toBe("open");
  });

  it("reports unknown ids", async () => {
    const { useCases } = testApp();
    await expect(useCases.complete.execute({ id: "nope" })).rejects.toThrow(TodoNotFoundError);
    await expect(useCases.remove.execute({ id: "nope" })).rejects.toThrow(TodoNotFoundError);
  });
});

describe("RenameTodo", () => {
  it("renames an open todo", async () => {
    const { useCases } = testApp();
    await useCases.add.execute({ title: "old" });
    expect((await useCases.rename.execute({ id: "t1", title: "new" })).title).toBe("new");
  });

  it("validates the title before looking the todo up", async () => {
    const { useCases } = testApp();
    // Unknown id AND bad title: the cheap validation error wins.
    await expect(useCases.rename.execute({ id: "missing", title: " " })).rejects.toThrow(ValidationError);
  });
});

describe("RemoveTodo", () => {
  it("deletes", async () => {
    const { useCases, repository } = testApp();
    await useCases.add.execute({ title: "a" });
    await useCases.remove.execute({ id: "t1" });
    expect(await repository.findAll()).toEqual([]);
  });
});

describe("ListTodos", () => {
  async function seeded() {
    const app = testApp("2026-12-20T09:00:00.000Z");
    const { useCases, clock } = app;
    await useCases.add.execute({ title: "undated" }); // t1
    await useCases.add.execute({ title: "due later", dueDate: day("2026-12-30") }); // t2
    await useCases.add.execute({ title: "due soon", dueDate: day("2026-12-21") }); // t3
    await useCases.add.execute({ title: "finished", dueDate: day("2026-12-20") }); // t4
    await useCases.complete.execute({ id: "t4" });
    clock.set("2026-12-23T09:00:00.000Z"); // t3 is now overdue
    return app;
  }

  it("orders open before completed, then by due date, undated last", async () => {
    const { useCases } = await seeded();
    const list = await useCases.list.execute({});
    expect(list.items.map((i) => i.id)).toEqual(["t3", "t2", "t1", "t4"]);
    expect(list.counts).toEqual({ open: 3, completed: 1, overdue: 1 });
  });

  it.each([
    ["open", ["t3", "t2", "t1"]],
    ["completed", ["t4"]],
    ["overdue", ["t3"]],
    ["all", ["t3", "t2", "t1", "t4"]],
  ] as const)("filters by %s", async (filter, expected) => {
    const { useCases } = await seeded();
    const list = await useCases.list.execute({ filter });
    expect(list.items.map((i) => i.id)).toEqual(expected);
  });

  it("marks overdue items in the output", async () => {
    const { useCases } = await seeded();
    const list = await useCases.list.execute({});
    expect(list.items.find((i) => i.id === "t3")!.overdue).toBe(true);
    expect(list.items.find((i) => i.id === "t2")!.overdue).toBe(false);
  });
});
