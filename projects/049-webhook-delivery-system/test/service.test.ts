import { describe, expect, it } from "vitest";
import { ConflictError, NotFoundError, ValidationError } from "../src/errors.js";
import { WebhookService } from "../src/service.js";
import { harness, testConfig } from "./helpers.js";

describe("WebhookService endpoints", () => {
  it("creates an endpoint, returns its secret once and hides it afterwards", async () => {
    const { service } = harness();
    const { endpoint, secret } = await service.createEndpoint({ url: "https://example.test/hook" });
    expect(secret).toMatch(/^whsec_/);
    expect(endpoint).toMatchObject({ url: "https://example.test/hook", eventTypes: ["*"], enabled: true });
    expect(endpoint).not.toHaveProperty("secrets");
    expect(await service.listEndpoints()).toEqual([endpoint]);
    expect(await service.getEndpoint(endpoint.id)).not.toHaveProperty("secrets");
  });

  it.each([
    [{ url: 42 }, /url must be a string/],
    [{ url: "not a url" }, /absolute URL/],
    [{ url: "ftp://example.test" }, /scheme/],
    [{ url: "https://user:pw@example.test" }, /credentials/],
    [{ url: "https://example.test", eventTypes: [] }, /non-empty/],
    [{ url: "https://example.test", eventTypes: ["bad type!"] }, /type must be/],
  ])("validates %j", async (input, message) => {
    const { service } = harness();
    await expect(service.createEndpoint(input)).rejects.toThrow(message);
  });

  it("requires https when configured", async () => {
    const { store, clock } = harness();
    const strict = new WebhookService(store, clock, { requireHttps: true });
    await expect(strict.createEndpoint({ url: "http://example.test" })).rejects.toThrow(ValidationError);
    await expect(strict.createEndpoint({ url: "https://example.test" })).resolves.toBeDefined();
  });

  it("rotates secrets keeping at most the previous one active", async () => {
    const { service, store } = harness();
    const { endpoint, secret: s1 } = await service.createEndpoint({ url: "https://example.test" });
    const { secret: s2 } = await service.rotateSecret(endpoint.id);
    expect((await store.getEndpoint(endpoint.id))!.secrets).toEqual([s2, s1]);
    const { secret: s3 } = await service.rotateSecret(endpoint.id);
    expect((await store.getEndpoint(endpoint.id))!.secrets).toEqual([s3, s2]);
  });

  it("reports unknown endpoints as not found", async () => {
    const { service } = harness();
    await expect(service.getEndpoint("ep_missing")).rejects.toThrow(NotFoundError);
    await expect(service.enableEndpoint("ep_missing")).rejects.toThrow(NotFoundError);
  });
});

describe("WebhookService.publish", () => {
  it("fans out to enabled endpoints subscribed to the type", async () => {
    const { service, store } = harness();
    const all = await service.createEndpoint({ url: "https://a.test" });
    const orders = await service.createEndpoint({ url: "https://b.test", eventTypes: ["order.created"] });
    await service.createEndpoint({ url: "https://c.test", eventTypes: ["invoice.paid"] });
    const disabled = await service.createEndpoint({ url: "https://d.test" });
    const d = (await store.getEndpoint(disabled.endpoint.id))!;
    await store.saveEndpoint({ ...d, enabled: false });

    const result = await service.publish({ type: "order.created", data: { id: 1 } });
    expect(result.created).toBe(true);
    expect(result.event.id).toMatch(/^evt_/);
    const deliveries = await service.listDeliveries({ eventId: result.event.id });
    expect(deliveries.map((x) => x.endpointId).sort()).toEqual(
      [all.endpoint.id, orders.endpoint.id].sort(),
    );
    expect(deliveries.every((x) => x.status === "pending")).toBe(true);
  });

  it("is idempotent on a producer-supplied id", async () => {
    const { service } = harness();
    await service.createEndpoint({ url: "https://a.test" });
    const first = await service.publish({ id: "order-1", type: "order.created", data: 1 });
    const second = await service.publish({ id: "order-1", type: "order.created", data: 2 });
    expect(second.created).toBe(false);
    expect(second.deliveryIds).toEqual(first.deliveryIds);
    expect(second.event.data).toBe(1);
  });

  it("rejects reusing an id for a different event type", async () => {
    const { service } = harness();
    await service.publish({ id: "x1", type: "order.created" });
    await expect(service.publish({ id: "x1", type: "order.deleted" })).rejects.toThrow(ConflictError);
  });

  it("validates type and id", async () => {
    const { service } = harness();
    await expect(service.publish({ type: "" })).rejects.toThrow(ValidationError);
    await expect(service.publish({ type: "*" })).rejects.toThrow(ValidationError);
    await expect(service.publish({ id: "has space", type: "a" })).rejects.toThrow(ValidationError);
  });
});

describe("WebhookService.replay", () => {
  async function deadDelivery() {
    const h = harness({ ...testConfig, maxAttempts: 1, disableAfterConsecutiveFailures: 0 });
    const { endpoint } = await h.service.createEndpoint({ url: "https://a.test" });
    h.transport.script("https://a.test/", { kind: "response", status: 500, bodySnippet: "" });
    const { deliveryIds } = await h.service.publish({ type: "order.created" });
    await h.worker.tick();
    return { ...h, endpointId: endpoint.id, deliveryId: deliveryIds[0]! };
  }

  it("resets a dead letter to pending with a fresh attempt budget", async () => {
    const { service, deliveryId } = await deadDelivery();
    expect((await service.listDeadLetters()).map((d) => d.id)).toEqual([deliveryId]);
    const replayed = await service.replay(deliveryId);
    expect(replayed).toMatchObject({ status: "pending", attemptCount: 0, replayCount: 1 });
    expect(replayed.deadLetteredAt).toBeUndefined();
    expect(await service.listDeadLetters()).toEqual([]);
    // History is preserved across the replay.
    expect((await service.getDelivery(deliveryId)).attempts).toHaveLength(1);
  });

  it("refuses to replay deliveries that are not dead", async () => {
    const { service, deliveryId } = await deadDelivery();
    await service.replay(deliveryId);
    await expect(service.replay(deliveryId)).rejects.toThrow(/Only dead-lettered/);
    await expect(service.replay("dlv_missing")).rejects.toThrow(NotFoundError);
  });

  it("refuses to replay onto a disabled endpoint", async () => {
    const { service, store, deliveryId, endpointId } = await deadDelivery();
    const ep = (await store.getEndpoint(endpointId))!;
    await store.saveEndpoint({ ...ep, enabled: false });
    await expect(service.replay(deliveryId)).rejects.toThrow(/disabled/);
    await service.enableEndpoint(endpointId);
    await expect(service.replay(deliveryId)).resolves.toMatchObject({ status: "pending" });
  });

  it("replays every dead letter for an endpoint", async () => {
    const { service, worker, endpointId } = await deadDelivery();
    await service.publish({ type: "order.created" });
    await worker.tick();
    expect(await service.listDeadLetters(endpointId)).toHaveLength(2);
    expect(await service.replayAllForEndpoint(endpointId)).toHaveLength(2);
    expect(await service.listDeadLetters(endpointId)).toHaveLength(0);
  });
});
