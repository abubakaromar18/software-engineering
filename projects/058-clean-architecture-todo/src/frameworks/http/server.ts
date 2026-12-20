import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { HttpRequest, HttpResponse, TodoHttpController } from "../../adapters/index.js";

export interface ServerOptions {
  readonly maxBodyBytes?: number;
  readonly log?: (message: string) => void;
}

class PayloadError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

/**
 * node:http glue. Translates IncomingMessage into the controller's neutral
 * HttpRequest, and the controller's HttpResponse back onto the wire. This is
 * the only file that would change if the service moved to another framework.
 */
export function createHttpServer(controller: TodoHttpController, options: ServerOptions = {}): Server {
  const maxBodyBytes = options.maxBodyBytes ?? 64 * 1024;
  const log = options.log ?? ((message: string) => console.error(message));

  return createServer((req, res) => {
    handle(req, res).catch((err: unknown) => {
      log(`Unhandled error for ${req.method} ${req.url}: ${err instanceof Error ? err.stack : String(err)}`);
      send(res, { status: 500, body: { error: { code: "internal", message: "Internal server error" } } });
    });
  });

  async function handle(req: IncomingMessage, res: ServerResponse): Promise<void> {
    let request: HttpRequest;
    try {
      request = await toHttpRequest(req, maxBodyBytes);
    } catch (err) {
      if (err instanceof PayloadError) {
        send(res, { status: err.status, body: { error: { code: "invalid_request", message: err.message } } });
        return;
      }
      throw err;
    }
    send(res, await controller.handle(request));
  }
}

async function toHttpRequest(req: IncomingMessage, maxBodyBytes: number): Promise<HttpRequest> {
  const url = new URL(req.url ?? "/", "http://localhost");
  return {
    method: req.method ?? "GET",
    path: url.pathname,
    query: Object.fromEntries(url.searchParams),
    body: await readJsonBody(req, maxBodyBytes),
  };
}

async function readJsonBody(req: IncomingMessage, maxBodyBytes: number): Promise<unknown> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of req) {
    size += (chunk as Buffer).length;
    if (size > maxBodyBytes) {
      throw new PayloadError(413, `Request body exceeds ${maxBodyBytes} bytes`);
    }
    chunks.push(chunk as Buffer);
  }
  if (size === 0) {
    return undefined;
  }
  try {
    return JSON.parse(Buffer.concat(chunks).toString("utf8"));
  } catch {
    throw new PayloadError(400, "Request body is not valid JSON");
  }
}

function send(res: ServerResponse, response: HttpResponse): void {
  if (res.headersSent) {
    res.end();
    return;
  }
  if (response.body === undefined) {
    res.writeHead(response.status).end();
    return;
  }
  const payload = JSON.stringify(response.body);
  res
    .writeHead(response.status, {
      "content-type": "application/json; charset=utf-8",
      "content-length": Buffer.byteLength(payload),
    })
    .end(payload);
}
