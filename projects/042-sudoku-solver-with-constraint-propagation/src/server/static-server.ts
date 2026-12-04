import { readFile } from "node:fs/promises";
import { createServer, type Server } from "node:http";
import { extname, resolve, sep } from "node:path";

const CONTENT_TYPES: Readonly<Record<string, string>> = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".map": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
};

export interface StaticMount {
  /** URL prefix, e.g. "/js/". "/" mounts at the root. */
  readonly prefix: string;
  /** Directory the prefix maps to. */
  readonly dir: string;
}

/**
 * Resolves a URL path to a file inside one of the mounts, or null.
 *
 * The containment check runs on the *resolved* path, so encoded traversal
 * ("/js/..%2F..%2Fetc/passwd") cannot escape the mounted directory.
 */
export function resolveStaticPath(mounts: readonly StaticMount[], urlPath: string): string | null {
  let decoded: string;
  try {
    decoded = decodeURIComponent(urlPath);
  } catch {
    return null;
  }
  if (decoded.includes("\0")) return null;
  if (decoded.endsWith("/")) decoded += "index.html";

  // Longest prefix wins so "/js/" takes precedence over "/".
  const mount = [...mounts].sort((a, b) => b.prefix.length - a.prefix.length).find((m) => decoded.startsWith(m.prefix));
  if (!mount) return null;

  const root = resolve(mount.dir);
  const file = resolve(root, `.${sep}${decoded.slice(mount.prefix.length)}`);
  if (file !== root && !file.startsWith(root + sep)) return null;
  if (!(extname(file) in CONTENT_TYPES)) return null; // serve only the asset types the app needs
  return file;
}

/**
 * Minimal read-only static file server for the UI. The solver runs entirely
 * in the browser, so the server has no API and no state.
 */
export function createStaticServer(mounts: readonly StaticMount[]): Server {
  return createServer((req, res) => {
    const send = (status: number, body: string | Buffer, type = "text/plain; charset=utf-8"): void => {
      res.writeHead(status, { "content-type": type, "x-content-type-options": "nosniff", "cache-control": "no-cache" });
      res.end(req.method === "HEAD" ? undefined : body);
    };

    if (req.method !== "GET" && req.method !== "HEAD") {
      res.setHeader("allow", "GET, HEAD");
      return send(405, "method not allowed");
    }
    const path = new URL(req.url ?? "/", "http://localhost").pathname;
    const file = resolveStaticPath(mounts, path);
    if (!file) return send(404, "not found");

    readFile(file).then(
      (body) => send(200, body, CONTENT_TYPES[extname(file)]),
      (err: NodeJS.ErrnoException) =>
        err.code === "ENOENT" || err.code === "EISDIR" ? send(404, "not found") : send(500, "internal error"),
    );
  });
}
