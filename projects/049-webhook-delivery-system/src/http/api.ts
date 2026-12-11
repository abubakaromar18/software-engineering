/**
 * Admin / producer HTTP API. Handlers are thin: parse input, call the
 * service, shape the response. All business rules live in WebhookService.
 */
import { createServer, type IncomingMessage, type Server } from "node:http";
import { timingSafeEqual, createHash } from "node:crypto";
import type { DeliveryStatus } from "../domain.js";
import { UnauthorizedError, ValidationError } from "../errors.js";
import type { Logger } from "../logger.js";
import type { WebhookService } from "../service.js";
import type { DeliveryFilter } from "../store.js";
import { Router, type Middleware } from "./router.js";

const DELIVERY_STATUSES: readonly DeliveryStatus[] = ["pending", "in_flight", "succeeded", "dead"];

export interface ApiOptions {
  adminToken?: string;
  logger: Logger;
}

export function createApi(service: WebhookService, options: ApiOptions): Server {
  const middleware: Middleware[] = options.adminToken ? [bearerAuth(options.adminToken)] : [];
  const router = new Router(options.logger, middleware);

  router
    .on("GET", "/health", async () => ({ status: 200, body: { status: "ok" } }))

    .on("POST", "/endpoints", async ({ body }) => {
      const input = asObject(body);
      const result = await service.createEndpoint({ url: input.url, eventTypes: input.eventTypes });
      // The secret is returned exactly once, at creation (like an API key).
      return { status: 201, body: { ...result.endpoint, secret: result.secret } };
    })
    .on("GET", "/endpoints", async () => ({ status: 200, body: await service.listEndpoints() }))
    .on("GET", "/endpoints/:id", async ({ params }) => ({
      status: 200,
      body: await service.getEndpoint(params.id!),
    }))
    .on("POST", "/endpoints/:id/rotate-secret", async ({ params }) => ({
      status: 200,
      body: await service.rotateSecret(params.id!),
    }))
    .on("POST", "/endpoints/:id/enable", async ({ params }) => ({
      status: 200,
      body: await service.enableEndpoint(params.id!),
    }))
    .on("POST", "/endpoints/:id/replay-dead-letters", async ({ params }) => ({
      status: 202,
      body: { replayed: await service.replayAllForEndpoint(params.id!) },
    }))

    .on("POST", "/events", async ({ body }) => {
      const input = asObject(body);
      const result = await service.publish({ id: input.id, type: input.type, data: input.data });
      return {
        // 202: accepted for asynchronous delivery. 200 on an idempotent repeat.
        status: result.created ? 202 : 200,
        body: { eventId: result.event.id, created: result.created, deliveryIds: result.deliveryIds },
      };
    })

    .on("GET", "/deliveries", async ({ query }) => ({
      status: 200,
      body: await service.listDeliveries(parseFilter(query)),
    }))
    .on("GET", "/deliveries/:id", async ({ params }) => ({
      status: 200,
      body: await service.getDelivery(params.id!),
    }))
    .on("POST", "/deliveries/:id/replay", async ({ params }) => ({
      status: 202,
      body: await service.replay(params.id!),
    }))
    .on("GET", "/dead-letters", async ({ query }) => ({
      status: 200,
      body: await service.listDeadLetters(query.get("endpointId") ?? undefined),
    }));

  return createServer(router.listener);
}

function bearerAuth(token: string): Middleware {
  // Compare fixed-length digests so neither content nor length leaks via timing.
  const expected = createHash("sha256").update(token).digest();
  return (req: IncomingMessage) => {
    if (req.url === "/health") return;
    const header = req.headers.authorization ?? "";
    const presented = header.startsWith("Bearer ") ? header.slice(7) : "";
    const actual = createHash("sha256").update(presented).digest();
    if (!timingSafeEqual(actual, expected)) throw new UnauthorizedError("Invalid or missing bearer token");
  };
}

function asObject(body: unknown): Record<string, unknown> {
  if (typeof body !== "object" || body === null || Array.isArray(body)) {
    throw new ValidationError("Request body must be a JSON object");
  }
  return body as Record<string, unknown>;
}

function parseFilter(query: URLSearchParams): DeliveryFilter {
  const filter: DeliveryFilter = {};
  const status = query.get("status");
  if (status !== null) {
    if (!DELIVERY_STATUSES.includes(status as DeliveryStatus)) {
      throw new ValidationError(`status must be one of ${DELIVERY_STATUSES.join(", ")}`);
    }
    filter.status = status as DeliveryStatus;
  }
  const endpointId = query.get("endpointId");
  if (endpointId !== null) filter.endpointId = endpointId;
  const eventId = query.get("eventId");
  if (eventId !== null) filter.eventId = eventId;
  return filter;
}
