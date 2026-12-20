import { describe, expect, it } from "vitest";
import { TodoCliController, TodoHttpController, type HttpRequest } from "../../src/adapters/index.js";
import { testApp } from "../support/fakes.js";

function request(method: string, path: string, body?: unknown, query: Record<string, string> = {}): HttpRequest {
  return { method, path, body, query };
}

describe("TodoHttpController", () => {
  function controller() {
    const app = testApp();
    return { ...app, http: new TodoHttpController(app.useCases) };
  }

  it("creates a todo and presents it as JSON", async () => {
    const { http } = controller();
    const res = await http.handle(request("POST", "/todos", { title: "Buy milk", due: "2026-12-22" }));
    expect(res).toEqual({
      status: 201,
      body: {
        id: "t1",
        title: "Buy milk",
        done: false,
        overdue: false,
        due: "2026-12-22",
        createdAt: "2026-12-20T09:00:00.000Z",
        completedAt: null,
      },
    });
  });

  it("runs the full lifecycle", async () => {
    const { http } = controller();
    await http.handle(request("POST", "/todos", { title: "a" }));

    expect((await http.handle(request("PATCH", "/todos/t1", { title: "b" }))).body).toMatchObject({ title: "b" });
    expect((await http.handle(request("POST", "/todos/t1/complete"))).body).toMatchObject({ done: true });
    expect((await http.handle(request("POST", "/todos/t1/reopen"))).body).toMatchObject({ done: false });

    const list = await http.handle(request("GET", "/todos", undefined, { filter: "open" }));
    expect(list.body).toMatchObject({ items: [{ id: "t1" }], summary: { open: 1, completed: 0, overdue: 0 } });

    expect(await http.handle(request("DELETE", "/todos/t1"))).toEqual({ status: 204 });
  });

  it.each([
    ["non-object body", request("POST", "/todos", ["x"]), 400],
    ["missing title", request("POST", "/todos", {}), 400],
    ["blank title (domain rule)", request("POST", "/todos", { title: "  " }), 400],
    ["impossible date", request("POST", "/todos", { title: "a", due: "2026-02-30" }), 400],
    ["badly formatted date", request("POST", "/todos", { title: "a", due: "next week" }), 400],
    ["past due date (domain rule)", request("POST", "/todos", { title: "a", due: "2020-01-01" }), 400],
    ["unknown filter", request("GET", "/todos", undefined, { filter: "soon" }), 400],
    ["unknown todo", request("POST", "/todos/zzz/complete"), 404],
    ["unknown route", request("GET", "/nope"), 404],
    ["wrong method", request("PUT", "/todos"), 405],
  ])("maps %s to %i", async (_name, req, status) => {
    const { http } = controller();
    const res = await http.handle(req);
    expect(res.status).toBe(status);
    expect(res.body).toMatchObject({ error: { message: expect.any(String) } });
  });

  it("maps an invalid state transition to 409", async () => {
    const { http } = controller();
    await http.handle(request("POST", "/todos", { title: "a" }));
    const res = await http.handle(request("POST", "/todos/t1/reopen"));
    expect(res).toMatchObject({ status: 409, body: { error: { code: "conflict" } } });
  });

  it("decodes path parameters and tolerates malformed escapes", async () => {
    const { http } = controller();
    expect((await http.handle(request("DELETE", "/todos/a%20b"))).body).toMatchObject({
      error: { message: "Todo a b was not found" },
    });
    expect((await http.handle(request("DELETE", "/todos/%E0%A4%A"))).status).toBe(404);
  });

  it("lets unexpected errors propagate to the framework layer", async () => {
    const { useCases } = testApp();
    const broken = new TodoHttpController({
      ...useCases,
      list: { execute: () => Promise.reject(new Error("boom")) } as unknown as typeof useCases.list,
    });
    await expect(broken.handle(request("GET", "/todos"))).rejects.toThrow("boom");
  });
});

describe("TodoCliController", () => {
  function setup() {
    const app = testApp();
    return { ...app, cli: new TodoCliController(app.useCases) };
  }

  it("adds, lists, completes, renames and removes", async () => {
    const { cli, clock } = setup();
    expect(await cli.run(["add", "Write", "README", "--due", "2026-12-21"])).toEqual({
      exitCode: 0,
      output: "[ ] Write README (due 2026-12-21)  #t1",
    });
    await cli.run(["add", "Tidy", "desk"]);
    clock.set("2026-12-22T08:00:00.000Z");

    expect((await cli.run(["list"])).output).toBe(
      ["[ ] Write README (due 2026-12-21) !overdue  #t1", "[ ] Tidy desk  #t2", "", "2 open, 0 completed, 1 overdue"].join(
        "\n",
      ),
    );
    expect((await cli.run(["done", "t1"])).output).toBe("[x] Write README (due 2026-12-21)  #t1");
    expect((await cli.run(["rename", "t2", "Tidy", "office"])).output).toBe("[ ] Tidy office  #t2");
    expect((await cli.run(["rm", "t2"])).output).toBe("Removed.");
    expect((await cli.run(["list", "open"])).output).toBe("No todos to show. (0 open, 1 completed, 0 overdue)");
  });

  it("uses exit code 2 for usage errors and 1 for rule violations", async () => {
    const { cli } = setup();
    expect((await cli.run(["frobnicate"])).exitCode).toBe(2);
    expect((await cli.run(["done"])).exitCode).toBe(2);
    expect((await cli.run(["add", "x", "--due"])).exitCode).toBe(2);
    expect((await cli.run(["list", "soon"])).exitCode).toBe(2);
    expect(await cli.run(["add"])).toEqual({ exitCode: 1, output: "error: Title must not be empty" });
    expect(await cli.run(["done", "t9"])).toEqual({ exitCode: 1, output: "error: Todo t9 was not found" });
  });

  it("prints usage", async () => {
    const { cli } = setup();
    expect((await cli.run([])).output).toMatch(/^Usage: todo/);
  });
});
