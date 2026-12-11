/**
 * A deliberately tiny router on top of node:http — enough for a JSON admin
 * API without pulling in a framework. Routes are "METHOD /path/:param".
 */
import type { IncomingMessage, ServerResponse } from "node:http";
import { AppError, NotFoundError, PayloadTooLargeError, ValidationError } from "../errors.js";
import type { Logger } from "../logger.js";

export interface RequestContext {
  params: Record<string, string>;
  query: URLSearchParams;
  /** Parsed JSON body (undefined for bodyless requests). */
  body: unknown;
  headers: IncomingMessage["headers"];
}

export interface JsonResponse {
  status: number;
  body?: unknown;
}

export type Handler = (ctx: RequestContext) => Promise<JsonResponse>;
export type Middleware = (req: IncomingMessage) => void;

interface Route {
  method: string;
  pattern: RegExp;
  paramNames: string[];
  handler: Handler;
}

const MAX_BODY_BYTES = 1024 * 1024;

export class Router {
  private readonly routes: Route[] = [];

  constructor(
    private readonly logger: Logger,
    private readonly middleware: Middleware[] = [],
  ) {}

  on(method: string, path: string, handler: Handler): this {
    const paramNames: string[] = [];
    const source = path
      .split("/")
      .map((segment) => {
        if (segment.startsWith(":")) {
          paramNames.push(segment.slice(1));
          return "([^/]+)";
        }
        return segment.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      })
      .join("/");
    this.routes.push({ method, pattern: new RegExp(`^${source}$`), paramNames, handler });
    return this;
  }

  /** The node:http request listener. Never throws; every error becomes JSON. */
  readonly listener = (req: IncomingMessage, res: ServerResponse): void => {
    this.handle(req)
      .catch((error: unknown) => this.toErrorResponse(error))
      .then((response) => send(res, response));
  };

  private async handle(req: IncomingMessage): Promise<JsonResponse> {
    const url = new URL(req.url ?? "/", "http://localhost");
    const pathMatches = this.routes.filter((r) => r.pattern.test(url.pathname));
    if (pathMatches.length === 0) throw new NotFoundError(`No route for ${url.pathname}`);
    const route = pathMatches.find((r) => r.method === req.method);
    if (!route) {
      return {
        status: 405,
        body: { error: "MethodNotAllowed", message: `Use ${pathMatches.map((r) => r.method).join(", ")}` },
      };
    }

    for (const mw of this.middleware) mw(req);

    const match = route.pattern.exec(url.pathname)!;
    const params: Record<string, string> = {};
    route.paramNames.forEach((name, i) => {
      params[name] = decodeURIComponent(match[i + 1] ?? "");
    });
    const body = await readJson(req);
    return route.handler({ params, query: url.searchParams, body, headers: req.headers });
  }

  private toErrorResponse(error: unknown): JsonResponse {
    if (error instanceof AppError) {
      return { status: error.httpStatus, body: { error: error.name, message: error.message } };
    }
    // Unknown errors are logged with detail but never leaked to the client.
    this.logger.error("unhandled request error", { error: String(error) });
    return { status: 500, body: { error: "InternalError", message: "Internal server error" } };
  }
}

async function readJson(req: IncomingMessage): Promise<unknown> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of req) {
    size += (chunk as Buffer).length;
    if (size > MAX_BODY_BYTES) throw new PayloadTooLargeError("Request body exceeds 1 MiB");
    chunks.push(chunk as Buffer);
  }
  if (size === 0) return undefined;
  const contentType = req.headers["content-type"] ?? "";
  if (!contentType.startsWith("application/json")) {
    throw new ValidationError("Content-Type must be application/json");
  }
  try {
    return JSON.parse(Buffer.concat(chunks).toString("utf8"));
  } catch {
    throw new ValidationError("Request body is not valid JSON");
  }
}

function send(res: ServerResponse, response: JsonResponse): void {
  const payload = response.body === undefined ? "" : JSON.stringify(response.body);
  res.writeHead(response.status, {
    "content-type": "application/json; charset=utf-8",
    "content-length": Buffer.byteLength(payload),
  });
  res.end(payload);
}
