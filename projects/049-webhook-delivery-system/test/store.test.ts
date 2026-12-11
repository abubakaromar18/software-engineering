import { describe, expect, it } from "vitest";
import type { Delivery } from "../src/domain.js";
import { InMemoryStore } from "../src/store.js";

const t0 = new Date("2026-01-01T00:00:00Z");
const at = (ms: number) => new Date(t0.getTime() + ms);

function delivery(id: string, dueInMs: number): Delivery {
  return {
    id,
    eventId: "evt",
    endpointId: "ep",
    status: "pending",
    attemptCount: 0,
    nextAttemptAt: at(dueInMs),
    replayCount: 0,
    createdAt: t0,
    updatedAt: t0,
  };
}

describe("InMemoryStore.claimDue", () => {
  it("claims only due deliveries, oldest first, up to the limit", async () => {
    const store = new InMemoryStore();
    await store.saveDelivery(delivery("late", 500));
    await store.saveDelivery(delivery("b", 200));
    await store.saveDelivery(delivery("a", 100));
    await store.saveDelivery(delivery("c", 300));

    const claimed = await store.claimDue(at(300), 2, 1_000);
    expect(claimed.map((d) => d.id)).toEqual(["a", "b"]);
    expect(claimed.every((d) => d.status === "in_flight")).toBe(true);
    expect(claimed[0]!.leaseExpiresAt).toEqual(at(1_300));
  });

  it("never hands the same delivery to two claimers while the lease holds", async () => {
    const store = new InMemoryStore();
    await store.saveDelivery(delivery("a", 0));
    const [first, second] = await Promise.all([
      store.claimDue(at(0), 10, 1_000),
      store.claimDue(at(0), 10, 1_000),
    ]);
    expect(first!.length + second!.length).toBe(1);
    expect(await store.claimDue(at(999), 10, 1_000)).toEqual([]);
  });

  it("reclaims in-flight deliveries whose lease expired (crashed worker)", async () => {
    const store = new InMemoryStore();
    await store.saveDelivery(delivery("a", 0));
    await store.claimDue(at(0), 10, 1_000);
    const reclaimed = await store.claimDue(at(1_000), 10, 1_000);
    expect(reclaimed.map((d) => d.id)).toEqual(["a"]);
  });

  it("isolates stored state from caller mutation", async () => {
    const store = new InMemoryStore();
    const d = delivery("a", 0);
    await store.saveDelivery(d);
    d.status = "dead";
    const fetched = (await store.getDelivery("a"))!;
    expect(fetched.status).toBe("pending");
    fetched.status = "succeeded";
    expect((await store.getDelivery("a"))!.status).toBe("pending");
  });

  it("inserts events idempotently", async () => {
    const store = new InMemoryStore();
    const event = { id: "evt_1", type: "x", data: 1, createdAt: t0 };
    expect(await store.insertEventIfAbsent(event)).toBe(true);
    expect(await store.insertEventIfAbsent({ ...event, data: 2 })).toBe(false);
    expect((await store.getEvent("evt_1"))!.data).toBe(1);
  });
});
