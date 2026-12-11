import { describe, expect, it, vi } from "vitest";
import { testConfig, harness, http, ok, refused } from "./helpers.js";
import { verify } from "../src/signing.js";
import type { Store } from "../src/store.js";

const URL_A = "https://a.test/";

async function setup(config = testConfig) {
  const h = harness(config);
  const { endpoint, secret } = await h.service.createEndpoint({ url: URL_A });
  return { ...h, endpointId: endpoint.id, secret };
}

describe("DeliveryWorker", () => {
  it("delivers a signed JSON envelope and marks the delivery succeeded", async () => {
    const { service, worker, transport, clock, secret } = await setup();
    transport.script(URL_A, ok());
    const { deliveryIds } = await service.publish({ id: "evt_1", type: "order.created", data: { n: 1 } });

    expect(await worker.tick()).toEqual({ claimed: 1, succeeded: 1, retried: 0, deadLettered: 0 });

    const request = transport.requests[0]!;
    expect(JSON.parse(request.body)).toEqual({
      id: "evt_1",
      type: "order.created",
      createdAt: clock.now().toISOString(),
      data: { n: 1 },
    });
    expect(request.headers["content-type"]).toBe("application/json");
    expect(() => verify(secret, request.headers, request.body, { now: clock.now() })).not.toThrow();

    const { delivery, attempts } = await service.getDelivery(deliveryIds[0]!);
    expect(delivery.status).toBe("succeeded");
    expect(attempts).toMatchObject([{ attemptNumber: 1, outcome: "success", statusCode: 200 }]);
  });

  it("retries with exponential backoff, then succeeds", async () => {
    const { service, worker, transport, clock } = await setup();
    transport.script(URL_A, http(503), refused, ok());
    const { deliveryIds } = await service.publish({ type: "order.created" });
    const id = deliveryIds[0]!;

    expect((await worker.tick()).retried).toBe(1);
    const afterFirst = (await service.getDelivery(id)).delivery;
    expect(afterFirst.status).toBe("pending");
    expect(afterFirst.lastError).toBe("HTTP 503");
    expect(afterFirst.nextAttemptAt.getTime() - clock.now().getTime()).toBe(1_000);

    // Not due yet: nothing is claimed.
    clock.advance(999);
    expect((await worker.tick()).claimed).toBe(0);
    clock.advance(1);
    expect((await worker.tick()).retried).toBe(1);
    const afterSecond = (await service.getDelivery(id)).delivery;
    expect(afterSecond.nextAttemptAt.getTime() - clock.now().getTime()).toBe(2_000);

    clock.advance(2_000);
    expect((await worker.tick()).succeeded).toBe(1);
    const { delivery, attempts } = await service.getDelivery(id);
    expect(delivery.status).toBe("succeeded");
    expect(delivery.lastError).toBeUndefined();
    expect(attempts.map((a) => a.outcome)).toEqual(["retryable", "retryable", "success"]);
    expect(attempts[1]!.error).toMatch(/ECONNREFUSED/);
  });

  it("keeps the same webhook-id but re-signs with a fresh timestamp on each retry", async () => {
    const { service, worker, transport, clock } = await setup();
    transport.script(URL_A, http(500), ok());
    await service.publish({ id: "evt_r", type: "order.created" });
    await worker.tick();
    clock.advance(60_000);
    await worker.tick();
    const [first, second] = transport.requests;
    expect(first!.headers["webhook-id"]).toBe(second!.headers["webhook-id"]);
    expect(Number(second!.headers["webhook-timestamp"]) - Number(first!.headers["webhook-timestamp"])).toBe(60);
  });

  it("honours a longer Retry-After but caps it at maxDelay", async () => {
    const { service, worker, transport, clock } = await setup();
    transport.script(URL_A, http(429, "30"), http(429, "86400"), ok());
    const { deliveryIds } = await service.publish({ type: "order.created" });
    const id = deliveryIds[0]!;

    await worker.tick();
    let d = (await service.getDelivery(id)).delivery;
    expect(d.nextAttemptAt.getTime() - clock.now().getTime()).toBe(30_000);

    clock.advance(30_000);
    await worker.tick();
    d = (await service.getDelivery(id)).delivery;
    expect(d.nextAttemptAt.getTime() - clock.now().getTime()).toBe(testConfig.backoff.maxDelayMs);
  });

  it("dead-letters after maxAttempts retryable failures", async () => {
    const { service, worker, transport, clock } = await setup();
    transport.script(URL_A, http(500));
    const { deliveryIds } = await service.publish({ type: "order.created" });
    for (let i = 0; i < testConfig.maxAttempts; i++) {
      await worker.tick();
      clock.advance(testConfig.backoff.maxDelayMs);
    }
    const { delivery, attempts } = await service.getDelivery(deliveryIds[0]!);
    expect(delivery.status).toBe("dead");
    expect(delivery.deadLetteredAt).toBeDefined();
    expect(attempts).toHaveLength(testConfig.maxAttempts);
    expect(transport.requests).toHaveLength(testConfig.maxAttempts);
    expect((await worker.tick()).claimed).toBe(0);
  });

  it("dead-letters immediately on a non-retryable response", async () => {
    const { service, worker, transport } = await setup();
    transport.script(URL_A, http(400));
    const { deliveryIds } = await service.publish({ type: "order.created" });
    expect((await worker.tick()).deadLettered).toBe(1);
    const { delivery } = await service.getDelivery(deliveryIds[0]!);
    expect(delivery).toMatchObject({ status: "dead", attemptCount: 1, lastError: "HTTP 400" });
  });

  it("disables the endpoint when the receiver answers 410 Gone", async () => {
    const { service, worker, transport, endpointId } = await setup();
    transport.script(URL_A, http(410));
    await service.publish({ type: "order.created" });
    await worker.tick();
    const endpoint = await service.getEndpoint(endpointId);
    expect(endpoint.enabled).toBe(false);
    expect(endpoint.disabledReason).toMatch(/410/);
  });

  it("trips the endpoint circuit breaker after consecutive dead letters", async () => {
    const { service, worker, transport, endpointId } = await setup();
    transport.script(URL_A, http(400));
    for (let i = 0; i < testConfig.disableAfterConsecutiveFailures; i++) {
      await service.publish({ type: "order.created" });
      await worker.tick();
    }
    const endpoint = await service.getEndpoint(endpointId);
    expect(endpoint.enabled).toBe(false);
    expect(endpoint.disabledReason).toBe("3 consecutive deliveries failed");

    // New events no longer fan out to it.
    expect((await service.publish({ type: "order.created" })).deliveryIds).toEqual([]);
  });

  it("resets the failure streak on success", async () => {
    const { service, worker, transport, endpointId } = await setup();
    transport.script(URL_A, http(400), http(400), ok(), http(400), http(400));
    for (let i = 0; i < 5; i++) {
      await service.publish({ type: "order.created" });
      await worker.tick();
    }
    const endpoint = await service.getEndpoint(endpointId);
    expect(endpoint.enabled).toBe(true);
    expect(endpoint.consecutiveFailures).toBe(2);
  });

  it("dead-letters pending work without an HTTP call if its endpoint was disabled", async () => {
    const { service, worker, transport, store, endpointId } = await setup();
    const { deliveryIds } = await service.publish({ type: "order.created" });
    const ep = (await store.getEndpoint(endpointId))!;
    await store.saveEndpoint({ ...ep, enabled: false });
    expect((await worker.tick()).deadLettered).toBe(1);
    expect(transport.requests).toHaveLength(0);
    expect((await service.getDelivery(deliveryIds[0]!)).delivery.lastError).toMatch(/disabled/);
  });

  it("delivers a replayed dead letter", async () => {
    const { service, worker, transport } = await setup();
    transport.script(URL_A, http(400), ok());
    const { deliveryIds } = await service.publish({ type: "order.created" });
    await worker.tick();
    await service.replay(deliveryIds[0]!);
    expect((await worker.tick()).succeeded).toBe(1);
    const { delivery, attempts } = await service.getDelivery(deliveryIds[0]!);
    expect(delivery).toMatchObject({ status: "succeeded", replayCount: 1, attemptCount: 1 });
    expect(attempts).toHaveLength(2);
  });

  it("processes a batch concurrently, limited by batchSize", async () => {
    const { service, worker, transport } = await setup({ ...testConfig, batchSize: 2 });
    transport.script(URL_A, ok());
    for (let i = 0; i < 5; i++) await service.publish({ type: "order.created" });
    expect((await worker.tick()).claimed).toBe(2);
    await worker.drain();
    expect(await service.listDeliveries({ status: "succeeded" })).toHaveLength(5);
  });

  it("survives a store failure for one delivery and leaves it to lease expiry", async () => {
    const { service, worker, transport, store, clock } = await setup();
    transport.script(URL_A, ok());
    const { deliveryIds } = await service.publish({ type: "order.created" });

    const failing = store as Store;
    const original = failing.appendAttempt.bind(store);
    failing.appendAttempt = async () => {
      throw new Error("disk full");
    };
    expect(await worker.tick()).toEqual({ claimed: 1, succeeded: 0, retried: 0, deadLettered: 0 });
    failing.appendAttempt = original;

    // Still leased: not reclaimable until the lease expires.
    expect((await worker.tick()).claimed).toBe(0);
    clock.advance(testConfig.leaseMs);
    expect((await worker.tick()).succeeded).toBe(1);
    expect((await service.getDelivery(deliveryIds[0]!)).delivery.status).toBe("succeeded");
  });

  it("start/stop runs the polling loop and shuts down gracefully", async () => {
    const { service, worker, transport } = await setup({ ...testConfig, pollIntervalMs: 10 });
    transport.script(URL_A, ok());
    worker.start();
    worker.start(); // idempotent
    await service.publish({ type: "order.created" });
    await vi.waitFor(async () =>
      expect(await service.listDeliveries({ status: "succeeded" })).toHaveLength(1),
    );
    await worker.stop();
  });
});

