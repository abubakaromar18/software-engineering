import { TodoNotFoundError, type TodoUseCases } from "../../application/index.js";
import { InvalidTransitionError, ValidationError } from "../../domain/index.js";
import { jsonPresenter } from "../presenters/todo-presenter.js";
import { BadRequestError, type HttpRequest, type HttpResponse } from "./http.js";
import { asObject, optionalDay, parseFilter, requireString } from "./input.js";

type Handler = (request: HttpRequest, params: Record<string, string>) => Promise<HttpResponse>;

interface Route {
  readonly method: string;
  readonly segments: readonly string[];
  readonly handler: Handler;
}

/**
 * HTTP controller for the todo API.
 *
 * Responsibilities, and nothing more: match a route, turn the request into a
 * use-case input, call the interactor, hand the output to the presenter, and
 * translate failures into status codes. All business decisions happen inside
 * the use cases it calls.
 *
 *   GET    /todos?filter=open|completed|overdue|all
 *   POST   /todos                 { "title": "...", "due": "YYYY-MM-DD" }
 *   PATCH  /todos/:id             { "title": "..." }
 *   POST   /todos/:id/complete
 *   POST   /todos/:id/reopen
 *   DELETE /todos/:id
 */
export class TodoHttpController {
  private readonly routes: readonly Route[];

  constructor(private readonly useCases: TodoUseCases) {
    this.routes = [
      route("GET", "/todos", async (req) => {
        const list = await this.useCases.list.execute({ filter: parseFilter(req.query["filter"]) });
        return { status: 200, body: jsonPresenter.list(list) };
      }),
      route("POST", "/todos", async (req) => {
        const fields = asObject(req.body);
        const dto = await this.useCases.add.execute({
          title: requireString(fields, "title"),
          dueDate: optionalDay(fields, "due"),
        });
        return { status: 201, body: jsonPresenter.todo(dto) };
      }),
      route("PATCH", "/todos/:id", async (req, { id }) => {
        const fields = asObject(req.body);
        const dto = await this.useCases.rename.execute({ id: id!, title: requireString(fields, "title") });
        return { status: 200, body: jsonPresenter.todo(dto) };
      }),
      route("POST", "/todos/:id/complete", async (_req, { id }) => {
        const dto = await this.useCases.complete.execute({ id: id! });
        return { status: 200, body: jsonPresenter.todo(dto) };
      }),
      route("POST", "/todos/:id/reopen", async (_req, { id }) => {
        const dto = await this.useCases.reopen.execute({ id: id! });
        return { status: 200, body: jsonPresenter.todo(dto) };
      }),
      route("DELETE", "/todos/:id", async (_req, { id }) => {
        await this.useCases.remove.execute({ id: id! });
        return { status: 204 };
      }),
    ];
  }

  async handle(request: HttpRequest): Promise<HttpResponse> {
    const segments = splitPath(request.path);
    const pathMatches = this.routes
      .map((r) => ({ route: r, params: matchSegments(r.segments, segments) }))
      .filter((m): m is { route: Route; params: Record<string, string> } => m.params !== null);

    if (pathMatches.length === 0) {
      return error(404, "not_found", `No route for ${request.path}`);
    }
    const match = pathMatches.find((m) => m.route.method === request.method);
    if (match === undefined) {
      return error(405, "method_not_allowed", `${request.method} is not allowed on ${request.path}`);
    }

    try {
      return await match.route.handler(request, match.params);
    } catch (err) {
      return toErrorResponse(err);
    }
  }
}

/** Map every known failure type to a status code; anything else is a bug. */
function toErrorResponse(err: unknown): HttpResponse {
  if (err instanceof BadRequestError || err instanceof ValidationError) {
    return error(400, "invalid_request", err.message);
  }
  if (err instanceof TodoNotFoundError) {
    return error(404, "not_found", err.message);
  }
  if (err instanceof InvalidTransitionError) {
    return error(409, "conflict", err.message);
  }
  throw err;
}

function error(status: number, code: string, message: string): HttpResponse {
  return { status, body: { error: { code, message } } };
}

function route(method: string, pattern: string, handler: Handler): Route {
  return { method, segments: splitPath(pattern), handler };
}

function splitPath(path: string): string[] {
  return path.split("/").filter((s) => s.length > 0);
}

function matchSegments(pattern: readonly string[], actual: readonly string[]): Record<string, string> | null {
  if (pattern.length !== actual.length) {
    return null;
  }
  const params: Record<string, string> = {};
  for (const [i, part] of pattern.entries()) {
    const value = actual[i]!;
    if (part.startsWith(":")) {
      params[part.slice(1)] = safeDecode(value);
    } else if (part !== value) {
      return null;
    }
  }
  return params;
}

/** Malformed escapes (e.g. "%E0%A4%A") are left as-is rather than crashing routing. */
function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}
