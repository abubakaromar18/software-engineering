/**
 * Persistence port. The interface is async and shaped around the operations
 * a relational implementation would need (notably `claimDue`, which maps to
 * `UPDATE ... WHERE status='pending' AND next_attempt_at <= now
 *  ... FOR UPDATE SKIP LOCKED` in Postgres), so swapping the in-memory
 * adapter for a database one does not change the service or worker.
 */
import type {
  Attempt,
  Delivery,
  DeliveryId,
  DeliveryStatus,
  Endpoint,
  EndpointId,
  EventId,
  WebhookEvent,
} from "./domain.js";

export interface DeliveryFilter {
  status?: DeliveryStatus;
  endpointId?: EndpointId;
  eventId?: EventId;
}

export interface Store {
  saveEndpoint(endpoint: Endpoint): Promise<void>;
  getEndpoint(id: EndpointId): Promise<Endpoint | undefined>;
  listEndpoints(): Promise<Endpoint[]>;

  /** Inserts the event unless one with the same id exists. Returns true if inserted. */
  insertEventIfAbsent(event: WebhookEvent): Promise<boolean>;
  getEvent(id: EventId): Promise<WebhookEvent | undefined>;

  saveDelivery(delivery: Delivery): Promise<void>;
  getDelivery(id: DeliveryId): Promise<Delivery | undefined>;
  listDeliveries(filter?: DeliveryFilter): Promise<Delivery[]>;

  /**
   * Atomically leases up to `limit` deliveries that are due: pending ones
   * whose nextAttemptAt has passed, plus in_flight ones whose lease expired
   * (their worker died). Claimed deliveries become in_flight with a new lease.
   */
  claimDue(now: Date, limit: number, leaseMs: number): Promise<Delivery[]>;

  appendAttempt(attempt: Attempt): Promise<void>;
  listAttempts(deliveryId: DeliveryId): Promise<Attempt[]>;
}

/**
 * Single-process store. Values are cloned on the way in and out so callers
 * can never mutate stored state by accident (the aliasing bug that makes
 * in-memory fakes behave differently from real databases).
 */
export class InMemoryStore implements Store {
  private readonly endpoints = new Map<EndpointId, Endpoint>();
  private readonly events = new Map<EventId, WebhookEvent>();
  private readonly deliveries = new Map<DeliveryId, Delivery>();
  private readonly attempts = new Map<DeliveryId, Attempt[]>();

  async saveEndpoint(endpoint: Endpoint): Promise<void> {
    this.endpoints.set(endpoint.id, structuredClone(endpoint));
  }

  async getEndpoint(id: EndpointId): Promise<Endpoint | undefined> {
    return cloneOrUndefined(this.endpoints.get(id));
  }

  async listEndpoints(): Promise<Endpoint[]> {
    return [...this.endpoints.values()].map((e) => structuredClone(e));
  }

  async insertEventIfAbsent(event: WebhookEvent): Promise<boolean> {
    if (this.events.has(event.id)) return false;
    this.events.set(event.id, structuredClone(event));
    return true;
  }

  async getEvent(id: EventId): Promise<WebhookEvent | undefined> {
    return cloneOrUndefined(this.events.get(id));
  }

  async saveDelivery(delivery: Delivery): Promise<void> {
    this.deliveries.set(delivery.id, structuredClone(delivery));
  }

  async getDelivery(id: DeliveryId): Promise<Delivery | undefined> {
    return cloneOrUndefined(this.deliveries.get(id));
  }

  async listDeliveries(filter: DeliveryFilter = {}): Promise<Delivery[]> {
    return [...this.deliveries.values()]
      .filter(
        (d) =>
          (filter.status === undefined || d.status === filter.status) &&
          (filter.endpointId === undefined || d.endpointId === filter.endpointId) &&
          (filter.eventId === undefined || d.eventId === filter.eventId),
      )
      .sort((a, b) => a.createdAt.getTime() - b.createdAt.getTime())
      .map((d) => structuredClone(d));
  }

  async claimDue(now: Date, limit: number, leaseMs: number): Promise<Delivery[]> {
    const t = now.getTime();
    const due = [...this.deliveries.values()]
      .filter(
        (d) =>
          (d.status === "pending" && d.nextAttemptAt.getTime() <= t) ||
          (d.status === "in_flight" && (d.leaseExpiresAt?.getTime() ?? 0) <= t),
      )
      // Oldest-due first so a backlog drains fairly.
      .sort((a, b) => a.nextAttemptAt.getTime() - b.nextAttemptAt.getTime())
      .slice(0, limit);

    // JavaScript is single-threaded, so filter + mutate here is atomic with
    // respect to other claimDue calls — the property a DB lock provides.
    for (const d of due) {
      d.status = "in_flight";
      d.leaseExpiresAt = new Date(t + leaseMs);
      d.updatedAt = now;
    }
    return due.map((d) => structuredClone(d));
  }

  async appendAttempt(attempt: Attempt): Promise<void> {
    const list = this.attempts.get(attempt.deliveryId) ?? [];
    list.push(structuredClone(attempt));
    this.attempts.set(attempt.deliveryId, list);
  }

  async listAttempts(deliveryId: DeliveryId): Promise<Attempt[]> {
    return (this.attempts.get(deliveryId) ?? []).map((a) => structuredClone(a));
  }
}

function cloneOrUndefined<T>(value: T | undefined): T | undefined {
  return value === undefined ? undefined : structuredClone(value);
}
