import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { TodoHttpController } from "../../src/adapters/index.js";
import { loadConfig, DEFAULT_DATA_FILE } from "../../src/frameworks/config.js";
import { composeUseCases } from "../../src/frameworks/container.js";
import { createHttpServer } from "../../src/frameworks/http/server.js";
import { JsonFileRecordStore } from "../../src/frameworks/persistence/json-file-record-store.js";
import { FakeClock, SequentialIds } from "../support/fakes.js";

let dir: string;

beforeEach(async () => {
  dir = await mkdtemp(join(tmpdir(), "clean-todo-"));
});

afterEach(async () => {
  await rm(dir, { recursive: true, force: true });
});

describe("loadConfig", () => {
  it("applies defaults", () => {
    expect(loadConfig({})).toEqual({ host: "127.0.0.1", port: 3000, dataFile: DEFAULT_DATA_FILE });
  });

  it("reads overrides and the in-memory switch", () => {
    expect(loadConfig({ TODO_PORT: "0", TODO_HOST: "0.0.0.0", TODO_DATA_FILE: ":memory:" })).toEqual({
      host: "0.0.0.0",
      port: 0,
      dataFile: null,
    });
  });

  it("rejects bad ports", () => {
    expect(() => loadConfig({ TODO_PORT: "http" })).toThrow(/TODO_PORT/);
    expect(() => loadConfig({ TODO_PORT: "70000" })).toThrow(/TODO_PORT/);
  });
});

describe("JsonFileRecordStore", () => {
  it("treats a missing file as empty and creates directories on write", async () => {
    const path = join(dir, "nested", "todos.json");
    const store = new JsonFileRecordStore(path);
    expect(await store.load()).toEqual([]);

    const record = {
      id: "a",
      title: "x",
      status: "open" as const,
      createdAt: "2026-12-20T00:00:00.000Z",
      dueDate: null,
      completedAt: null,
    };
    await store.replaceAll([record]);
    expect(JSON.parse(await readFile(path, "utf8"))).toEqual({ version: 1, todos: [record] });
    expect(await new JsonFileRecordStore(path).load()).toEqual([record]);
  });

  it("refuses corrupt or unversioned files instead of overwriting them", async () => {
    const path = join(dir, "todos.json");
    await writeFile(path, "{ not json");
    await expect(new JsonFileRecordStore(path).load()).rejects.toThrow(/not valid JSON/);
    await writeFile(path, JSON.stringify({ todos: [] }));
    await expect(new JsonFileRecordStore(path).load()).rejects.toThrow(/version 1/);
  });

  it("persists across separately composed apps", async () => {
    const path = join(dir, "todos.json");
    const clock = new FakeClock(new Date("2026-12-20T09:00:00.000Z"));
    const first = composeUseCases({ store: new JsonFileRecordStore(path), clock, ids: new SequentialIds() });
    await first.add.execute({ title: "survives restart" });

    const second = composeUseCases({ store: new JsonFileRecordStore(path), clock });
    expect((await second.list.execute({})).items.map((i) => i.title)).toEqual(["survives restart"]);
  });
});

describe("HTTP server (end to end)", () => {
  async function withServer(run: (base: string) => Promise<void>, logs: string[] = []): Promise<void> {
    const useCases = composeUseCases({
      store: new JsonFileRecordStore(join(dir, "todos.json")),
      clock: new FakeClock(new Date("2026-12-20T09:00:00.000Z")),
      ids: new SequentialIds(),
    });
    const server = createHttpServer(new TodoHttpController(useCases), {
      maxBodyBytes: 1024,
      log: (m) => logs.push(m),
    });
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    const { port } = server.address() as AddressInfo;
    try {
      await run(`http://127.0.0.1:${port}`);
    } finally {
      await new Promise((resolve) => server.close(resolve));
    }
  }

  it("serves the API over real sockets", async () => {
    await withServer(async (base) => {
      const created = await fetch(`${base}/todos`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ title: "From HTTP", due: "2026-12-31" }),
      });
      expect(created.status).toBe(201);
      expect(created.headers.get("content-type")).toMatch(/application\/json/);
      expect(await created.json()).toMatchObject({ id: "t1", title: "From HTTP", due: "2026-12-31" });

      const done = await fetch(`${base}/todos/t1/complete`, { method: "POST" });
      expect(await done.json()).toMatchObject({ done: true });

      const list = await fetch(`${base}/todos?filter=completed`);
      expect(await list.json()).toMatchObject({ items: [{ id: "t1" }], summary: { completed: 1 } });

      const deleted = await fetch(`${base}/todos/t1`, { method: "DELETE" });
      expect(deleted.status).toBe(204);
      expect(await deleted.text()).toBe("");
    });
  });

  it("rejects invalid JSON and oversized bodies", async () => {
    await withServer(async (base) => {
      const bad = await fetch(`${base}/todos`, { method: "POST", body: "{oops" });
      expect(bad.status).toBe(400);
      expect(await bad.json()).toMatchObject({ error: { message: "Request body is not valid JSON" } });

      const huge = await fetch(`${base}/todos`, {
        method: "POST",
        body: JSON.stringify({ title: "x".repeat(5000) }),
      });
      expect(huge.status).toBe(413);
    });
  });

  it("turns unexpected failures into a logged 500", async () => {
    await writeFile(join(dir, "todos.json"), "corrupt");
    const logs: string[] = [];
    await withServer(async (base) => {
      const res = await fetch(`${base}/todos`);
      expect(res.status).toBe(500);
      expect(await res.json()).toEqual({ error: { code: "internal", message: "Internal server error" } });
    }, logs);
    expect(logs.join("\n")).toMatch(/not valid JSON/);
  });
});
