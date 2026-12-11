/**
 * Core domain model for the webhook delivery system.
 *
 * The model separates three concepts that are easy to conflate:
 *   - an Event is something that happened in the producer (published once);
 *   - an Endpoint is a subscriber URL with its own signing secret(s);
 *   - a Delivery is the job of getting ONE event to ONE endpoint, and owns
 *     the retry state machine. A single event fans out to many deliveries.
 */

export type EndpointId = string;
export type EventId = string;
export type DeliveryId = string;

/** Wildcard subscription: an endpoint subscribed to "*" receives every event type. */
export const ALL_EVENTS = "*";

export interface Endpoint {
  id: EndpointId;
  url: string;
  /** Event types this endpoint subscribes to, or ["*"] for all. */
  eventTypes: string[];
  /**
   * Signing secrets, newest first. During a rotation grace period the
   * sender signs with every secret so receivers can switch over at leisure.
   */
  secrets: string[];
  enabled: boolean;
  disabledReason?: string;
  /** Number of deliveries in a row that ended in the dead-letter list. */
  consecutiveFailures: number;
  createdAt: Date;
}

export interface WebhookEvent {
  id: EventId;
  type: string;
  data: unknown;
  createdAt: Date;
}

/**
 * Delivery lifecycle:
 *
 *   pending ──claim──▶ in_flight ──2xx──▶ succeeded
 *      ▲                  │
 *      └──retryable───────┤
 *                         └──fatal / attempts exhausted──▶ dead ──replay──▶ pending
 *
 * An in_flight delivery whose lease expires (worker crashed mid-attempt) is
 * claimable again, which is why delivery is at-least-once.
 */
export type DeliveryStatus = "pending" | "in_flight" | "succeeded" | "dead";

export interface Delivery {
  id: DeliveryId;
  eventId: EventId;
  endpointId: EndpointId;
  status: DeliveryStatus;
  /** Attempts made in the current generation (reset by replay). */
  attemptCount: number;
  nextAttemptAt: Date;
  leaseExpiresAt?: Date;
  lastError?: string;
  deadLetteredAt?: Date;
  /** How many times an operator has replayed this delivery. */
  replayCount: number;
  createdAt: Date;
  updatedAt: Date;
}

export type AttemptOutcome = "success" | "retryable" | "fatal";

/** Immutable audit record of a single HTTP attempt. */
export interface Attempt {
  deliveryId: DeliveryId;
  attemptNumber: number;
  startedAt: Date;
  durationMs: number;
  outcome: AttemptOutcome;
  statusCode?: number;
  error?: string;
  /** First few hundred bytes of the response body, for debugging receivers. */
  responseSnippet?: string;
}

/** The JSON envelope POSTed to subscribers. */
export interface WebhookEnvelope {
  id: EventId;
  type: string;
  createdAt: string;
  data: unknown;
}

export function subscribes(endpoint: Endpoint, eventType: string): boolean {
  return endpoint.eventTypes.includes(ALL_EVENTS) || endpoint.eventTypes.includes(eventType);
}

export function toEnvelope(event: WebhookEvent): WebhookEnvelope {
  return {
    id: event.id,
    type: event.type,
    createdAt: event.createdAt.toISOString(),
    data: event.data,
  };
}
