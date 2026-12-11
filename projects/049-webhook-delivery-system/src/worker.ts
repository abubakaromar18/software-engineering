/**
 * The delivery worker: claims due deliveries, signs and sends them, records
 * every attempt, and drives each delivery's state machine forward.
 *
 * `tick()` performs one claim-and-process cycle and is what tests call;
 * `start()`/`stop()` wrap it in a polling loop for the real process. Several
 * workers (or processes, with a shared database store) can run at once —
 * leases in `Store.claimDue` keep them from attempting the same delivery.
 */
import { backoffDelay, parseRetryAfter, type RandomSource } from "./backoff.js";
import { classify } from "./classify.js";
import type { Clock } from "./clock.js";
import type { DeliveryConfig } from "./config.js";
import { type Delivery, type Endpoint, toEnvelope } from "./domain.js";
import type { Logger } from "./logger.js";
import { sign } from "./signing.js";
import type { Store } from "./store.js";
import type { Transport } from "./transport.js";

export interface TickResult {
  claimed: number;
  succeeded: number;
  retried: number;
  deadLettered: number;
}

type Resolution = "succeeded" | "retried" | "deadLettered";

const USER_AGENT = "webhook-delivery-system/1.0";

export class DeliveryWorker {
  private timer: NodeJS.Timeout | undefined;
  private running: Promise<TickResult | undefined> | undefined;
  private stopped = true;

  constructor(
    private readonly store: Store,
    private readonly transport: Transport,
    private readonly clock: Clock,
    private readonly config: DeliveryConfig,
    private readonly logger: Logger,
    private readonly random: RandomSource = Math.random,
  ) {}

  /** Claims one batch of due deliveries and attempts them concurrently. */
  async tick(): Promise<TickResult> {
    const claimed = await this.store.claimDue(
      this.clock.now(),
      this.config.batchSize,
      this.config.leaseMs,
    );
    const result: TickResult = { claimed: claimed.length, succeeded: 0, retried: 0, deadLettered: 0 };
    const settled = await Promise.allSettled(claimed.map((d) => this.process(d)));
    settled.forEach((outcome, i) => {
      if (outcome.status === "fulfilled") {
        result[outcome.value] += 1;
      } else {
        // A store failure mid-process: the lease will expire and another
        // tick will pick the delivery up again, so log and move on.
        this.logger.error("delivery processing failed", {
          deliveryId: claimed[i]?.id,
          error: String(outcome.reason),
        });
      }
    });
    return result;
  }

  /** Runs ticks until the queue is drained. Handy for tests and the demo. */
  async drain(maxTicks = 1_000): Promise<void> {
    for (let i = 0; i < maxTicks; i++) {
      if ((await this.tick()).claimed === 0) return;
    }
    throw new Error(`drain() did not finish within ${maxTicks} ticks`);
  }

  start(): void {
    if (!this.stopped) return;
    this.stopped = false;
    const loop = async (): Promise<void> => {
      if (this.stopped) return;
      this.running = this.tick().catch((error: unknown) => {
        this.logger.error("worker tick failed", { error: String(error) });
        return undefined;
      });
      const result = await this.running;
      if (this.stopped) return;
      // A full batch means there is probably a backlog: go again immediately.
      const busy = result?.claimed === this.config.batchSize;
      this.timer = setTimeout(() => void loop(), busy ? 0 : this.config.pollIntervalMs);
    };
    void loop();
  }

  /** Stops polling and waits for the in-progress tick to finish (graceful shutdown). */
  async stop(): Promise<void> {
    this.stopped = true;
    if (this.timer) clearTimeout(this.timer);
    await this.running;
  }

  private async process(delivery: Delivery): Promise<Resolution> {
    const endpoint = await this.store.getEndpoint(delivery.endpointId);
    if (!endpoint || !endpoint.enabled) {
      // Endpoint deleted/disabled while the delivery waited. Dead-letter it
      // without an HTTP attempt so it can be replayed once re-enabled.
      return this.deadLetter(delivery, endpoint, "endpoint disabled or removed", false);
    }
    const event = await this.store.getEvent(delivery.eventId);
    if (!event) {
      return this.deadLetter(delivery, endpoint, "event not found", false);
    }

    const attemptNumber = delivery.attemptCount + 1;
    const startedAt = this.clock.now();
    const body = JSON.stringify(toEnvelope(event));
    const headers = {
      "content-type": "application/json",
      "user-agent": USER_AGENT,
      ...sign(endpoint.secrets, event.id, body, startedAt),
    };

    const startMs = performance.now();
    const result = await this.transport.send({
      url: endpoint.url,
      headers,
      body,
      timeoutMs: this.config.timeoutMs,
    });
    const durationMs = Math.round(performance.now() - startMs);
    const classification = classify(result);

    await this.store.appendAttempt({
      deliveryId: delivery.id,
      attemptNumber,
      startedAt,
      durationMs,
      outcome: classification.outcome,
      ...(result.kind === "response"
        ? { statusCode: result.status, responseSnippet: result.bodySnippet }
        : { error: result.message }),
    });
    delivery.attemptCount = attemptNumber;

    const log = { deliveryId: delivery.id, endpointId: endpoint.id, eventId: event.id, attemptNumber };

    if (classification.outcome === "success") {
      const now = this.clock.now();
      delivery.status = "succeeded";
      delivery.updatedAt = now;
      delete delivery.leaseExpiresAt;
      delete delivery.lastError;
      await this.store.saveDelivery(delivery);
      // Re-read before writing: a concurrent delivery may have changed it.
      const fresh = await this.store.getEndpoint(endpoint.id);
      if (fresh && fresh.consecutiveFailures !== 0) {
        fresh.consecutiveFailures = 0;
        await this.store.saveEndpoint(fresh);
      }
      this.logger.info("delivery succeeded", log);
      return "succeeded";
    }

    delivery.lastError = classification.reason;

    if (classification.endpointGone) {
      endpoint.enabled = false;
      endpoint.disabledReason = "receiver responded 410 Gone";
      await this.store.saveEndpoint(endpoint);
      this.logger.warn("endpoint disabled by receiver", { endpointId: endpoint.id });
    }

    const canRetry =
      classification.outcome === "retryable" && attemptNumber < this.config.maxAttempts;
    if (!canRetry) {
      return this.deadLetter(delivery, endpoint, classification.reason, true);
    }

    const now = this.clock.now();
    const backoff = backoffDelay(this.config.backoff, attemptNumber, this.random);
    const retryAfter =
      result.kind === "response" ? parseRetryAfter(result.retryAfter, now) : undefined;
    // Honour Retry-After when it asks for MORE patience than our schedule,
    // but never beyond our own ceiling — a receiver can't park work forever.
    const delay = Math.min(Math.max(backoff, retryAfter ?? 0), this.config.backoff.maxDelayMs);

    delivery.status = "pending";
    delivery.nextAttemptAt = new Date(now.getTime() + delay);
    delivery.updatedAt = now;
    delete delivery.leaseExpiresAt;
    await this.store.saveDelivery(delivery);
    this.logger.info("delivery scheduled for retry", {
      ...log,
      reason: classification.reason,
      retryInMs: delay,
    });
    return "retried";
  }

  private async deadLetter(
    delivery: Delivery,
    endpoint: Endpoint | undefined,
    reason: string,
    countsAgainstEndpoint: boolean,
  ): Promise<Resolution> {
    const now = this.clock.now();
    delivery.status = "dead";
    delivery.lastError = reason;
    delivery.deadLetteredAt = now;
    delivery.updatedAt = now;
    delete delivery.leaseExpiresAt;
    await this.store.saveDelivery(delivery);
    this.logger.warn("delivery dead-lettered", {
      deliveryId: delivery.id,
      endpointId: delivery.endpointId,
      reason,
    });

    if (endpoint && countsAgainstEndpoint) {
      await this.recordEndpointFailure(endpoint);
    }
    return "deadLettered";
  }

  /**
   * Endpoint-level circuit breaker: a receiver that keeps exhausting retries
   * is disabled so the worker stops spending attempts (and connections) on it.
   */
  private async recordEndpointFailure(endpoint: Endpoint): Promise<void> {
    // Re-read: concurrent deliveries to the same endpoint may have updated it.
    const fresh = (await this.store.getEndpoint(endpoint.id)) ?? endpoint;
    fresh.consecutiveFailures += 1;
    const threshold = this.config.disableAfterConsecutiveFailures;
    if (fresh.enabled && threshold > 0 && fresh.consecutiveFailures >= threshold) {
      fresh.enabled = false;
      fresh.disabledReason = `${fresh.consecutiveFailures} consecutive deliveries failed`;
      this.logger.warn("endpoint disabled", { endpointId: fresh.id, reason: fresh.disabledReason });
    }
    await this.store.saveEndpoint(fresh);
  }
}
