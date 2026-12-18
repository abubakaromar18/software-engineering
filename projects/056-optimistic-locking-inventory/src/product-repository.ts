import type { PrismaClient } from "./generated/prisma/client.js";
import { OptimisticLockError, ProductNotFoundError } from "./errors.js";

export interface ProductSnapshot {
  id: number;
  sku: string;
  name: string;
  quantity: number;
  version: number;
}

export interface VersionedChange {
  quantity: number;
  delta: number;
  reason: string;
}

const snapshotFields = { id: true, sku: true, name: true, quantity: true, version: true } as const;

/**
 * Persistence for products. The key method is {@link applyVersioned}: it is the
 * only way to change stock, and it refuses to write over a version it was not
 * given. There is deliberately no "update without version" method.
 */
export class ProductRepository {
  constructor(private readonly prisma: PrismaClient) {}

  async create(sku: string, name: string, quantity: number): Promise<ProductSnapshot> {
    return this.prisma.product.create({ data: { sku, name, quantity }, select: snapshotFields });
  }

  async findBySku(sku: string): Promise<ProductSnapshot | null> {
    return this.prisma.product.findUnique({ where: { sku }, select: snapshotFields });
  }

  async getBySku(sku: string): Promise<ProductSnapshot> {
    const product = await this.findBySku(sku);
    if (!product) throw new ProductNotFoundError(sku);
    return product;
  }

  /**
   * Compare-and-set on the version column, plus an audit row, atomically:
   *
   *   UPDATE Product SET quantity = ?, version = version + 1
   *   WHERE sku = ? AND version = ?
   *
   * If the WHERE clause matched no row we re-read to tell "deleted / never
   * existed" apart from "someone else won the race", and the transaction is
   * rolled back so no StockMovement is recorded for a rejected write.
   */
  async applyVersioned(
    sku: string,
    expectedVersion: number,
    change: VersionedChange,
  ): Promise<ProductSnapshot> {
    return this.prisma.$transaction(async (tx) => {
      const { count } = await tx.product.updateMany({
        where: { sku, version: expectedVersion },
        data: { quantity: change.quantity, version: { increment: 1 } },
      });

      if (count === 0) {
        const current = await tx.product.findUnique({ where: { sku }, select: { version: true } });
        if (!current) throw new ProductNotFoundError(sku);
        throw new OptimisticLockError(sku, expectedVersion, current.version);
      }

      const updated = await tx.product.findUniqueOrThrow({ where: { sku }, select: snapshotFields });
      await tx.stockMovement.create({
        data: {
          productId: updated.id,
          delta: change.delta,
          reason: change.reason,
          version: updated.version,
        },
      });
      return updated;
    });
  }

  async movements(sku: string): Promise<Array<{ delta: number; reason: string; version: number }>> {
    return this.prisma.stockMovement.findMany({
      where: { product: { sku } },
      orderBy: { version: "asc" },
      select: { delta: true, reason: true, version: true },
    });
  }
}
