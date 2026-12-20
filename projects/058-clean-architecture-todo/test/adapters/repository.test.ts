import { describe, expect, it } from "vitest";
import {
  InMemoryRecordStore,
  RecordStoreTodoRepository,
  fromRecord,
  toRecord,
  type RecordStore,
  type TodoRecord,
} from "../../src/adapters/index.js";
import { Title, Todo, todoId } from "../../src/domain/index.js";
import { day } from "../support/fakes.js";

function todo(id: string, title = "task"): Todo {
  return Todo.create({ id: todoId(id), title: Title.of(title), createdAt: day("2026-12-20"), dueDate: day("2026-12-25") });
}

describe("todo record mapping", () => {
  it("round-trips through the JSON-safe record", () => {
    const original = todo("a");
    original.complete(new Date("2026-12-21T08:00:00.000Z"));
    const record = toRecord(original);

    expect(record).toEqual({
      id: "a",
      title: "task",
      status: "completed",
      createdAt: "2026-12-20T00:00:00.000Z",
      dueDate: "2026-12-25T00:00:00.000Z",
      completedAt: "2026-12-21T08:00:00.000Z",
    });
    expect(fromRecord(JSON.parse(JSON.stringify(record))).snapshot()).toEqual(original.snapshot());
  });
});

describe("RecordStoreTodoRepository", () => {
  it("inserts, updates, finds and deletes", async () => {
    const repository = new RecordStoreTodoRepository(new InMemoryRecordStore());
    await repository.save(todo("a"));
    await repository.save(todo("b"));
    await repository.save(todo("a", "renamed"));

    expect((await repository.findAll()).map((t) => [t.id, t.title.value])).toEqual([
      ["a", "renamed"],
      ["b", "task"],
    ]);
    expect((await repository.findById(todoId("b")))?.title.value).toBe("task");
    expect(await repository.findById(todoId("zzz"))).toBeNull();
    expect(await repository.delete(todoId("a"))).toBe(true);
    expect(await repository.delete(todoId("a"))).toBe(false);
  });

  it("hands out independent copies so callers cannot mutate storage", async () => {
    const repository = new RecordStoreTodoRepository(new InMemoryRecordStore());
    await repository.save(todo("a"));
    const loaded = (await repository.findById(todoId("a")))!;
    loaded.complete(new Date());
    expect((await repository.findById(todoId("a")))!.status).toBe("open");
  });

  it("serialises concurrent writes so none are lost", async () => {
    // A store with a slow, yielding load makes the read-modify-write race real.
    class SlowStore implements RecordStore {
      private records: TodoRecord[] = [];
      async load() {
        await new Promise((resolve) => setTimeout(resolve, 1));
        return structuredClone(this.records);
      }
      async replaceAll(records: TodoRecord[]) {
        this.records = structuredClone(records);
      }
    }
    const repository = new RecordStoreTodoRepository(new SlowStore());
    await Promise.all(Array.from({ length: 20 }, (_, i) => repository.save(todo(`id${i}`))));
    expect(await repository.findAll()).toHaveLength(20);
  });

  it("keeps working after a failed write", async () => {
    let fail = true;
    const inner = new InMemoryRecordStore();
    const flaky: RecordStore = {
      load: () => inner.load(),
      replaceAll: async (records) => {
        if (fail) {
          fail = false;
          throw new Error("disk full");
        }
        await inner.replaceAll(records);
      },
    };
    const repository = new RecordStoreTodoRepository(flaky);
    await expect(repository.save(todo("a"))).rejects.toThrow("disk full");
    await repository.save(todo("b"));
    expect((await repository.findAll()).map((t) => t.id)).toEqual(["b"]);
  });
});
