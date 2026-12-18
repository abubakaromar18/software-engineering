import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { OptimisticLockError, ProductNotFoundError } from "../src/errors.js";
import { ProductRepository } from "../src/product-repository.js";
import { createTestDb, type TestDb } from "./helpers.js";

describe("ProductRepository.applyVersioned", () => {
  let db: TestDb;
  let repo: ProductRepository;

  beforeEach(async () => {
    db = createTestDb();
    repo = new ProductRepository(db.prisma);
    await repo.create("KB-01", "Keyboard", 10);
  });
  afterEach(() => db.dispose());

  it("starts new products at version 0", async () => {
    expect(await repo.getBySku("KB-01")).toMatchObject({ quantity: 10, version: 0 });
  });

  it("writes and bumps the version when the expected version matches", async () => {
    const updated = await repo.applyVersioned("KB-01", 0, { quantity: 7, delta: -3, reason: "order" });
    expect(updated).toMatchObject({ quantity: 7, version: 1 });
    expect(await repo.movements("KB-01")).toEqual([{ delta: -3, reason: "order", version: 1 }]);
  });

  it("rejects a stale version and reports the current one", async () => {
    await repo.applyVersioned("KB-01", 0, { quantity: 9, delta: -1, reason: "order" });

    const stale = repo.applyVersioned("KB-01", 0, { quantity: 5, delta: -5, reason: "order" });
    await expect(stale).rejects.toBeInstanceOf(OptimisticLockError);
    await expect(stale).rejects.toMatchObject({ expectedVersion: 0, actualVersion: 1 });

    // The losing write changed nothing: neither the row nor the audit log.
    expect(await repo.getBySku("KB-01")).toMatchObject({ quantity: 9, version: 1 });
    expect(await repo.movements("KB-01")).toHaveLength(1);
  });

  it("rejects a version from the future too", async () => {
    await expect(
      repo.applyVersioned("KB-01", 3, { quantity: 1, delta: -9, reason: "order" }),
    ).rejects.toMatchObject({ expectedVersion: 3, actualVersion: 0 });
  });

  it("distinguishes a missing product from a conflict", async () => {
    await expect(
      repo.applyVersioned("NOPE-1", 0, { quantity: 1, delta: 1, reason: "x" }),
    ).rejects.toBeInstanceOf(ProductNotFoundError);
  });

  it("lets exactly one of two writers holding the same version win", async () => {
    const results = await Promise.allSettled([
      repo.applyVersioned("KB-01", 0, { quantity: 8, delta: -2, reason: "clerk A" }),
      repo.applyVersioned("KB-01", 0, { quantity: 12, delta: 2, reason: "clerk B" }),
    ]);
    expect(results.filter((r) => r.status === "fulfilled")).toHaveLength(1);
    const rejected = results.filter((r): r is PromiseRejectedResult => r.status === "rejected");
    expect(rejected).toHaveLength(1);
    expect(rejected[0]!.reason).toBeInstanceOf(OptimisticLockError);
    expect((await repo.getBySku("KB-01")).version).toBe(1);
  });

  it("enforces one movement per version at the schema level", async () => {
    const product = await repo.getBySku("KB-01");
    await db.prisma.stockMovement.create({ data: { productId: product.id, delta: 0, reason: "a", version: 1 } });
    await expect(
      db.prisma.stockMovement.create({ data: { productId: product.id, delta: 0, reason: "b", version: 1 } }),
    ).rejects.toThrow();
  });
});
