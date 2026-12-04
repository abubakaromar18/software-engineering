import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { DEFAULT_CONFIG, loadConfig } from "../src/server/config.js";
import { createStaticServer, resolveStaticPath, type StaticMount } from "../src/server/static-server.js";

const root = mkdtempSync(join(tmpdir(), "sudoku-static-"));
const publicDir = join(root, "public");
const scriptDir = join(root, "dist");
mkdirSync(join(scriptDir, "web"), { recursive: true });
mkdirSync(publicDir);
writeFileSync(join(publicDir, "index.html"), "<h1>hi</h1>");
writeFileSync(join(scriptDir, "web", "app.js"), "export {};");
writeFileSync(join(root, "secret.js"), "nope");

const mounts: StaticMount[] = [
  { prefix: "/", dir: publicDir },
  { prefix: "/js/", dir: scriptDir },
];

describe("resolveStaticPath", () => {
  it("maps URLs into the longest matching mount", () => {
    expect(resolveStaticPath(mounts, "/")).toBe(join(publicDir, "index.html"));
    expect(resolveStaticPath(mounts, "/js/web/app.js")).toBe(join(scriptDir, "web", "app.js"));
  });

  it("blocks traversal, including encoded forms", () => {
    expect(resolveStaticPath(mounts, "/js/../secret.js")).toBeNull();
    expect(resolveStaticPath(mounts, "/js/..%2F..%2Fsecret.js")).toBeNull();
    expect(resolveStaticPath(mounts, "/%2e%2e/secret.js")).toBeNull();
    expect(resolveStaticPath(mounts, "/bad%E0%A4%A")).toBeNull();
    expect(resolveStaticPath(mounts, "/a%00.js")).toBeNull();
  });

  it("only serves known asset types", () => {
    expect(resolveStaticPath(mounts, "/notes.txt")).toBeNull();
  });
});

describe("static server", () => {
  const server = createStaticServer(mounts);
  let base = "";
  beforeAll(async () => {
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  });
  afterAll(() => new Promise<void>((resolve) => server.close(() => resolve())));

  it("serves files with content types and safety headers", async () => {
    const page = await fetch(`${base}/`);
    expect(page.status).toBe(200);
    expect(page.headers.get("content-type")).toMatch(/text\/html/);
    expect(page.headers.get("x-content-type-options")).toBe("nosniff");
    expect(await page.text()).toBe("<h1>hi</h1>");

    const script = await fetch(`${base}/js/web/app.js`);
    expect(script.headers.get("content-type")).toMatch(/javascript/);
  });

  it("returns 404 for missing or forbidden paths and 405 for writes", async () => {
    expect((await fetch(`${base}/missing.css`)).status).toBe(404);
    expect((await fetch(`${base}/js/..%2Fsecret.js`)).status).toBe(404);
    const post = await fetch(`${base}/`, { method: "POST" });
    expect(post.status).toBe(405);
    expect(post.headers.get("allow")).toBe("GET, HEAD");
  });
});

describe("loadConfig", () => {
  it("uses defaults and overrides from the environment", () => {
    expect(loadConfig({})).toEqual(DEFAULT_CONFIG);
    expect(loadConfig({ PORT: "9000", HOST: "0.0.0.0", PUBLIC_DIR: "www" })).toMatchObject({
      port: 9000,
      host: "0.0.0.0",
      publicDir: "www",
    });
  });

  it("rejects invalid ports", () => {
    expect(() => loadConfig({ PORT: "abc" })).toThrow(/PORT/);
    expect(() => loadConfig({ PORT: "70000" })).toThrow(/PORT/);
  });
});
