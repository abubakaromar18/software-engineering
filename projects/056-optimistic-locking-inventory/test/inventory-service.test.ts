import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  InsufficientStockError,
  OptimisticLockError,
  ProductNotFoundError,
  ValidationError,
} from "../src/errors.js";
import { InventoryService } from "../src/inventory-service.js";
import { ProductRepository } from "../src/product-repository.js";
import { createTestDb, instantRetry, type TestDb } from "./helpers.js";

describe("InventoryService", () => {
  let db: TestDb;
  let repo: ProductRepository;
  let service: InventoryService;
  let retries: number;

  beforeEach(async () => {
    db = createTestDb();
    repo = new ProductRepository(db.prisma);
    retries = 0;
    service = new InventoryService(repo, { ...instantRetry, onRetry: () => void retries++ });
    await service.addProduct("MUG-42", "Coffee mug", 15);
  });
  afterEach(() => db.dispose());

  describe("validation", () => {
    it.each([
      ["lowercase sku", () => service.addProduct("mug", "Mug", 1)],
      ["blank name", () => service.addProduct("MUG-1", "  ", 1)],
      ["negative quantity", () => service.addProduct("MUG-1", "Mug", -1)],
      ["fractional reserve", () => service.reserve("MUG-42", 1.5)],
      ["zero receive", () => service.receive("MUG-42", 0)],
      ["negative expected version", () => service.setQuantity("MUG-42", 1, -1)],
    ])("rejects %s", async (_label, call) => {
      await expect(call()).rejects.toBeInstanceOf(ValidationError);
    });

    it("reports unknown products", async () => {
      await expect(service.reserve("NOPE-1", 1)).rejects.toBeInstanceOf(ProductNotFoundError);
    });
  });

  describe("setQuantity (client-held version)", () => {
    it("succeeds with the version the client read", async () => {
      const { version } = await service.getProduct("MUG-42");
      const updated = await service.setQuantity("MUG-42", 20, version);
      expect(updated).toMatchObject({ quantity: 20, version: version + 1 });
      expect(await repo.movements("MUG-42")).toEqual([{ delta: 5, reason: "stock-take", version: 1 }]);
    });

    it("surfaces a conflict instead of retrying, so the user can review the new value", async () => {
      const seenByClerk = await service.getProduct("MUG-42");
      await service.reserve("MUG-42", 3); // someone sells 3 while the clerk is counting

      await expect(service.setQuantity("MUG-42", 15, seenByClerk.version)).rejects.toBeInstanceOf(
        OptimisticLockError,
      );
      expect(await service.getProduct("MUG-42")).toMatchObject({ quantity: 12, version: 1 });
      expect(retries).toBe(0);
    });
  });

  describe("reserve / receive (server-side retry)", () => {
    it("never oversells under concurrent orders", async () => {
      const orders = Array.from({ length: 25 }, (_, i) => service.reserve("MUG-42", 1, `order-${i}`));
      const results = await Promise.allSettled(orders);

      const ok = results.filter((r) => r.status === "fulfilled");
      const failed = results.filter((r): r is PromiseRejectedResult => r.status === "rejected");
      expect(ok).toHaveLength(15);
      expect(failed).toHaveLength(10);
      for (const f of failed) expect(f.reason).toBeInstanceOf(InsufficientStockError);

      const product = await service.getProduct("MUG-42");
      expect(product).toMatchObject({ quantity: 0, version: 15 });
      // Interleaved reads mean some writers lost the race and had to retry.
      expect(retries).toBeGreaterThan(0);
    });

    it("keeps an audit trail that sums to the final quantity, one entry per version", async () => {
      await Promise.all([
        service.receive("MUG-42", 10),
        service.reserve("MUG-42", 4),
        service.reserve("MUG-42", 2),
        service.receive("MUG-42", 1),
      ]);
      const product = await service.getProduct("MUG-42");
      const movements = await repo.movements("MUG-42");

      expect(product.quantity).toBe(15 + 10 - 4 - 2 + 1);
      expect(movements.map((m) => m.version)).toEqual([1, 2, 3, 4]);
      expect(15 + movements.reduce((sum, m) => sum + m.delta, 0)).toBe(product.quantity);
    });

    it("re-checks stock on each retry attempt", async () => {
      // 15 in stock; two orders of 10 race. Whichever loses the race retries,
      // re-reads 5 left, and must fail with InsufficientStock rather than succeed.
      const results = await Promise.allSettled([service.reserve("MUG-42", 10), service.reserve("MUG-42", 10)]);
      expect(results.map((r) => r.status).sort()).toEqual(["fulfilled", "rejected"]);
      expect((await service.getProduct("MUG-42")).quantity).toBe(5);
    });

    it("gives up with a conflict when retries are exhausted", async () => {
      const impatient = new InventoryService(repo, { ...instantRetry, maxAttempts: 1 });
      const results = await Promise.allSettled(
        Array.from({ length: 5 }, () => impatient.reserve("MUG-42", 1)),
      );
      const conflicts = results.filter(
        (r) => r.status === "rejected" && r.reason instanceof OptimisticLockError,
      );
      expect(conflicts.length).toBeGreaterThan(0);
      const succeeded = results.filter((r) => r.status === "fulfilled").length;
      expect((await service.getProduct("MUG-42")).quantity).toBe(15 - succeeded);
    });
  });
});

describe("without a version check (the bug this project prevents)", () => {
  let db: TestDb;
  beforeEach(() => {
    db = createTestDb();
  });
  afterEach(() => db.dispose());

  it("loses updates when read-modify-write races", async () => {
    await db.prisma.product.create({ data: { sku: "PEN-1", name: "Pen", quantity: 10 } });

    // Naive: read, compute, write — with no condition on the write.
    const naiveReserve = async (amount: number) => {
      const p = await db.prisma.product.findUniqueOrThrow({ where: { sku: "PEN-1" } });
      await db.prisma.product.update({ where: { sku: "PEN-1" }, data: { quantity: p.quantity - amount } });
    };
    await Promise.all([naiveReserve(1), naiveReserve(1), naiveReserve(1)]);

    const { quantity } = await db.prisma.product.findUniqueOrThrow({ where: { sku: "PEN-1" } });
    // Three units were "sold" but stock only dropped by one: two updates were lost.
    expect(quantity).toBe(9);
  });
});
