/**
 * Framework-neutral request/response types.
 *
 * The node:http glue in the frameworks layer converts to and from these, so
 * controllers can be unit-tested with plain objects and could be mounted on
 * Express, Fastify or a Lambda handler without change.
 */

export type HttpMethod = "GET" | "POST" | "PATCH" | "DELETE";

export interface HttpRequest {
  readonly method: string;
  readonly path: string;
  readonly query: Readonly<Record<string, string>>;
  /** Already-parsed JSON body, or undefined when there was none. */
  readonly body: unknown;
}

export interface HttpResponse {
  readonly status: number;
  readonly body?: unknown;
}

/** Raised by controllers when the request itself is malformed. */
export class BadRequestError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "BadRequestError";
  }
}
