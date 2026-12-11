import { ManualClock } from "../src/clock.js";
import { type DeliveryConfig, defaultDeliveryConfig } from "../src/config.js";
import { silentLogger } from "../src/logger.js";
import { WebhookService } from "../src/service.js";
import { InMemoryStore } from "../src/store.js";
import type { Transport, TransportRequest, TransportResult } from "../src/transport.js";
import { DeliveryWorker } from "../src/worker.js";

/**
 * A transport whose responses are scripted per URL. Each call consumes the
 * next scripted result; the last one repeats once the script runs out.
 */
export class ScriptedTransport implements Transport {
  readonly requests: TransportRequest[] = [];
  private readonly scripts = new Map<string, TransportResult[]>();

  script(url: string, ...results: TransportResult[]): this {
    this.scripts.set(url, results);
    return this;
  }

  async send(request: TransportRequest): Promise<TransportResult> {
    this.requests.push(request);
    const script = this.scripts.get(request.url);
    if (!script || script.length === 0) throw new Error(`No script for ${request.url}`);
    return script.length > 1 ? script.shift()! : script[0]!;
  }
}

export const ok = (status = 200): TransportResult => ({ kind: "response", status, bodySnippet: "" });
export const http = (status: number, retryAfter?: string): TransportResult => ({
  kind: "response",
  status,
  bodySnippet: `status ${status}`,
  ...(retryAfter !== undefined ? { retryAfter } : {}),
});
export const refused: TransportResult = {
  kind: "network-error",
  timedOut: false,
  message: "fetch failed: connect ECONNREFUSED",
};

export const testConfig: DeliveryConfig = {
  ...defaultDeliveryConfig,
  maxAttempts: 4,
  backoff: { baseDelayMs: 1_000, maxDelayMs: 60_000, multiplier: 2 },
  disableAfterConsecutiveFailures: 3,
};

/** Wires the real service and worker around in-memory fakes. */
export function harness(config: DeliveryConfig = testConfig) {
  const store = new InMemoryStore();
  const clock = new ManualClock();
  const transport = new ScriptedTransport();
  // random() = 1 → backoff delay is exactly the ceiling: deterministic schedules.
  const worker = new DeliveryWorker(store, transport, clock, config, silentLogger, () => 1);
  const service = new WebhookService(store, clock, config);
  return { store, clock, transport, worker, service };
}
