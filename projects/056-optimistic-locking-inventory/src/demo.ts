/**
 * Walk-through of optimistic locking against a fresh SQLite database:
 *   1. two clerks edit the same product from the same version -> one gets a 409-style conflict
 *   2. 20 concurrent orders for 12 units -> retries resolve races, nothing is oversold
 */
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { loadConfig } from "./config.js";
import { createPrismaClient } from "./db.js";
import { InsufficientStockError, OptimisticLockError } from "./errors.js";
import { InventoryService } from "./inventory-service.js";
import { ProductRepository } from "./product-repository.js";
import { applyMigrations } from "./schema-bootstrap.js";

async function main(): Promise<void> {
  const dir = mkdtempSync(join(tmpdir(), "inventory-demo-"));
  const file = join(dir, "demo.db");
  applyMigrations(file, fileURLToPath(new URL("../prisma/migrations", import.meta.url)));

  const config = loadConfig();
  const prisma = createPrismaClient(`file:${file}`);
  let retries = 0;
  const repo = new ProductRepository(prisma);
  const service = new InventoryService(repo, { ...config.retry, onRetry: () => void retries++ });

  try {
    console.log("== 1. Two clerks, one version ==");
    await service.addProduct("KB-01", "Mechanical keyboard", 10);
    const alice = await service.getProduct("KB-01");
    const bob = await service.getProduct("KB-01");
    console.log(`Alice and Bob both read quantity=${alice.quantity} at version ${alice.version}`);

    const saved = await service.setQuantity("KB-01", 8, alice.version);
    console.log(`Alice saves 8          -> ok, now version ${saved.version}`);
    try {
      await service.setQuantity("KB-01", 12, bob.version);
    } catch (error) {
      if (!(error instanceof OptimisticLockError)) throw error;
      console.log(`Bob saves 12           -> rejected: ${error.message}`);
    }

    console.log("\n== 2. Twenty concurrent orders for twelve mugs ==");
    await service.addProduct("MUG-42", "Coffee mug", 12);
    const results = await Promise.allSettled(
      Array.from({ length: 20 }, (_, i) => service.reserve("MUG-42", 1, `order-${i + 1}`)),
    );
    const sold = results.filter((r) => r.status === "fulfilled").length;
    const outOfStock = results.filter(
      (r) => r.status === "rejected" && r.reason instanceof InsufficientStockError,
    ).length;
    const mug = await service.getProduct("MUG-42");
    const movements = await repo.movements("MUG-42");
    console.log(`sold=${sold} outOfStock=${outOfStock} retries=${retries}`);
    console.log(`final quantity=${mug.quantity} version=${mug.version} auditRows=${movements.length}`);
  } finally {
    await prisma.$disconnect();
    rmSync(dir, { recursive: true, force: true });
  }
}

main().catch((error: unknown) => {
  console.error(error);
  process.exitCode = 1;
});
