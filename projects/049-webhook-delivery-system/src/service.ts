/**
 * Application service: the use cases an operator or producer invokes
 * (register endpoints, publish events, inspect and replay deliveries).
 * It owns validation and state transitions that are NOT part of the
 * attempt loop; the DeliveryWorker owns those.
 */
import { randomUUID } from "node:crypto";
import type { Clock } from "./clock.js";
import type { DeliveryConfig } from "./config.js";
import {
  ALL_EVENTS,
  type Attempt,
  type Delivery,
  type DeliveryId,
  type Endpoint,
  type EndpointId,
  type WebhookEvent,
  subscribes,
} from "./domain.js";
import { ConflictError, NotFoundError, ValidationError } from "./errors.js";
import { generateSecret } from "./signing.js";
import type { DeliveryFilter, Store } from "./store.js";

/** Endpoints as exposed to callers: secrets are never echoed back after creation. */
export type EndpointView = Omit<Endpoint, "secrets">;

export interface CreateEndpointInput {
  url: unknown;
  eventTypes?: unknown;
}

export interface PublishInput {
  /** Optional producer-supplied id; makes publishing idempotent. */
  id?: unknown;
  type: unknown;
  data?: unknown;
}

export interface PublishResult {
  event: WebhookEvent;
  /** False when an event with this id was already published (idempotent replay). */
  created: boolean;
  deliveryIds: DeliveryId[];
}

const EVENT_TYPE_PATTERN = /^[A-Za-z0-9_.:-]{1,100}$/;
const EVENT_ID_PATTERN = /^[A-Za-z0-9_.:-]{1,128}$/;

export type IdGenerator = (prefix: string) => string;
export const uuidIds: IdGenerator = (prefix) => `${prefix}_${randomUUID().replaceAll("-", "")}`;

export class WebhookService {
  constructor(
    private readonly store: Store,
    private readonly clock: Clock,
    private readonly config: Pick<DeliveryConfig, "requireHttps">,
    private readonly newId: IdGenerator = uuidIds,
  ) {}

  // ── Endpoints ───────────────────────────────────────────────────────────

  async createEndpoint(input: CreateEndpointInput): Promise<{ endpoint: EndpointView; secret: string }> {
    const url = this.validateUrl(input.url);
    const eventTypes = validateEventTypes(input.eventTypes ?? [ALL_EVENTS]);
    const secret = generateSecret();
    const endpoint: Endpoint = {
      id: this.newId("ep"),
      url,
      eventTypes,
      secrets: [secret],
      enabled: true,
      consecutiveFailures: 0,
      createdAt: this.clock.now(),
    };
    await this.store.saveEndpoint(endpoint);
    return { endpoint: toView(endpoint), secret };
  }

  async listEndpoints(): Promise<EndpointView[]> {
    return (await this.store.listEndpoints()).map(toView);
  }

  async getEndpoint(id: EndpointId): Promise<EndpointView> {
    return toView(await this.requireEndpoint(id));
  }

  /**
   * Issues a new secret while keeping the previous one, so deliveries are
   * signed with both until the receiver has deployed the new secret.
   * Older secrets are dropped: at most two are ever active.
   */
  async rotateSecret(id: EndpointId): Promise<{ secret: string }> {
    const endpoint = await this.requireEndpoint(id);
    const secret = generateSecret();
    endpoint.secrets = [secret, ...endpoint.secrets].slice(0, 2);
    await this.store.saveEndpoint(endpoint);
    return { secret };
  }

  /** Re-enables an endpoint after an operator has fixed the receiver. */
  async enableEndpoint(id: EndpointId): Promise<EndpointView> {
    const endpoint = await this.requireEndpoint(id);
    endpoint.enabled = true;
    endpoint.consecutiveFailures = 0;
    delete endpoint.disabledReason;
    await this.store.saveEndpoint(endpoint);
    return toView(endpoint);
  }

  // ── Events ──────────────────────────────────────────────────────────────

  /**
   * Records an event and fans it out into one delivery per subscribed,
   * enabled endpoint. Publishing the same id twice is a no-op that returns
   * the original deliveries, so producers can safely retry publish calls.
   */
  async publish(input: PublishInput): Promise<PublishResult> {
    const type = validateEventType(input.type);
    const id = input.id === undefined ? this.newId("evt") : validateEventId(input.id);
    const now = this.clock.now();
    const event: WebhookEvent = { id, type, data: input.data ?? null, createdAt: now };

    const created = await this.store.insertEventIfAbsent(event);
    if (!created) {
      const existing = (await this.store.getEvent(id))!;
      if (existing.type !== type) {
        throw new ConflictError(`Event ${id} was already published with type "${existing.type}"`);
      }
      const deliveries = await this.store.listDeliveries({ eventId: id });
      return { event: existing, created: false, deliveryIds: deliveries.map((d) => d.id) };
    }

    const targets = (await this.store.listEndpoints()).filter(
      (e) => e.enabled && subscribes(e, type),
    );
    const deliveryIds: DeliveryId[] = [];
    for (const endpoint of targets) {
      const delivery: Delivery = {
        id: this.newId("dlv"),
        eventId: id,
        endpointId: endpoint.id,
        status: "pending",
        attemptCount: 0,
        nextAttemptAt: now,
        replayCount: 0,
        createdAt: now,
        updatedAt: now,
      };
      await this.store.saveDelivery(delivery);
      deliveryIds.push(delivery.id);
    }
    return { event, created: true, deliveryIds };
  }

  // ── Deliveries & dead letters ───────────────────────────────────────────

  async getDelivery(id: DeliveryId): Promise<{ delivery: Delivery; attempts: Attempt[] }> {
    const delivery = await this.store.getDelivery(id);
    if (!delivery) throw new NotFoundError(`Delivery ${id} not found`);
    return { delivery, attempts: await this.store.listAttempts(id) };
  }

  listDeliveries(filter: DeliveryFilter = {}): Promise<Delivery[]> {
    return this.store.listDeliveries(filter);
  }

  listDeadLetters(endpointId?: EndpointId): Promise<Delivery[]> {
    return this.store.listDeliveries({
      status: "dead",
      ...(endpointId !== undefined ? { endpointId } : {}),
    });
  }

  /**
   * Moves a dead-lettered delivery back to pending with a fresh attempt
   * budget. Its attempt history is kept, so the audit trail spans replays.
   */
  async replay(id: DeliveryId): Promise<Delivery> {
    const delivery = await this.store.getDelivery(id);
    if (!delivery) throw new NotFoundError(`Delivery ${id} not found`);
    if (delivery.status !== "dead") {
      throw new ConflictError(`Only dead-lettered deliveries can be replayed (status is ${delivery.status})`);
    }
    const endpoint = await this.requireEndpoint(delivery.endpointId);
    if (!endpoint.enabled) {
      throw new ConflictError(`Endpoint ${endpoint.id} is disabled; enable it before replaying`);
    }

    const now = this.clock.now();
    delivery.status = "pending";
    delivery.attemptCount = 0;
    delivery.nextAttemptAt = now;
    delivery.replayCount += 1;
    delivery.updatedAt = now;
    delete delivery.deadLetteredAt;
    delete delivery.leaseExpiresAt;
    await this.store.saveDelivery(delivery);
    return delivery;
  }

  /** Replays every dead letter for one endpoint — the usual post-outage action. */
  async replayAllForEndpoint(endpointId: EndpointId): Promise<DeliveryId[]> {
    await this.requireEndpoint(endpointId);
    const dead = await this.listDeadLetters(endpointId);
    const replayed: DeliveryId[] = [];
    for (const d of dead) replayed.push((await this.replay(d.id)).id);
    return replayed;
  }

  // ── Helpers ─────────────────────────────────────────────────────────────

  private async requireEndpoint(id: EndpointId): Promise<Endpoint> {
    const endpoint = await this.store.getEndpoint(id);
    if (!endpoint) throw new NotFoundError(`Endpoint ${id} not found`);
    return endpoint;
  }

  private validateUrl(value: unknown): string {
    if (typeof value !== "string") throw new ValidationError("url must be a string");
    let url: URL;
    try {
      url = new URL(value);
    } catch {
      throw new ValidationError("url must be an absolute URL");
    }
    const allowed = this.config.requireHttps ? ["https:"] : ["https:", "http:"];
    if (!allowed.includes(url.protocol)) {
      throw new ValidationError(`url scheme must be one of ${allowed.join(", ")}`);
    }
    if (url.username || url.password) {
      throw new ValidationError("url must not embed credentials");
    }
    return url.toString();
  }
}

function toView(endpoint: Endpoint): EndpointView {
  const { secrets: _secrets, ...view } = endpoint;
  return view;
}

function validateEventType(value: unknown): string {
  if (typeof value !== "string" || !EVENT_TYPE_PATTERN.test(value)) {
    throw new ValidationError("type must be 1-100 characters of [A-Za-z0-9_.:-]");
  }
  return value;
}

function validateEventId(value: unknown): string {
  if (typeof value !== "string" || !EVENT_ID_PATTERN.test(value)) {
    throw new ValidationError("id must be 1-128 characters of [A-Za-z0-9_.:-]");
  }
  return value;
}

function validateEventTypes(value: unknown): string[] {
  if (!Array.isArray(value) || value.length === 0) {
    throw new ValidationError("eventTypes must be a non-empty array");
  }
  const types = value.map((t) => (t === ALL_EVENTS ? ALL_EVENTS : validateEventType(t)));
  return [...new Set(types)];
}
