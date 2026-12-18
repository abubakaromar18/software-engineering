import type { RetryConfig } from "./config.js";
import { InsufficientStockError, ValidationError } from "./errors.js";
import type { ProductRepository, ProductSnapshot } from "./product-repository.js";
import { retryOnConflict, type RetryOptions } from "./retry.js";

/**
 * Use cases on top of the repository. Two styles of concurrency control:
 *
 * 1. Client-held version ({@link setQuantity}): the caller read version N
 *    (e.g. rendered it in a form, or sent it as an HTTP If-Match header) and
 *    the write only succeeds if the row is still at N. Conflicts go back to
 *    the caller, because a human decided the new value from stale data.
 *
 * 2. Server-side retry ({@link receive}, {@link reserve}): the change is a
 *    relative delta whose intent is still valid after a refetch, so the
 *    service re-reads and retries the compare-and-set itself.
 */
export class InventoryService {
  constructor(
    private readonly products: ProductRepository,
    private readonly retry: RetryConfig & Pick<RetryOptions, "sleep" | "random" | "onRetry">,
  ) {}

  async addProduct(sku: string, name: string, quantity: number): Promise<ProductSnapshot> {
    if (!/^[A-Z0-9-]{3,32}$/.test(sku)) {
      throw new ValidationError(`SKU must be 3-32 chars of A-Z, 0-9 or '-', got "${sku}"`);
    }
    if (name.trim() === "") throw new ValidationError("Name must not be empty");
    assertNonNegativeInt(quantity, "quantity");
    return this.products.create(sku, name.trim(), quantity);
  }

  getProduct(sku: string): Promise<ProductSnapshot> {
    return this.products.getBySku(sku);
  }

  /** Absolute stock count (e.g. after a physical stock-take); conflicts surface to the caller. */
  async setQuantity(
    sku: string,
    quantity: number,
    expectedVersion: number,
    reason = "stock-take",
  ): Promise<ProductSnapshot> {
    assertNonNegativeInt(quantity, "quantity");
    assertNonNegativeInt(expectedVersion, "expectedVersion");
    // The delta is computed from the row as it is now; if the version is stale
    // the write below rejects it anyway, so the delta is never recorded wrongly.
    const current = await this.products.getBySku(sku);
    return this.products.applyVersioned(sku, expectedVersion, {
      quantity,
      delta: quantity - current.quantity,
      reason,
    });
  }

  /** Adds incoming stock; safe to retry because "+n" is still the intent after a refetch. */
  async receive(sku: string, amount: number, reason = "receipt"): Promise<ProductSnapshot> {
    assertPositiveInt(amount, "amount");
    return this.adjust(sku, amount, reason);
  }

  /** Removes stock for an order, never letting it go below zero. */
  async reserve(sku: string, amount: number, reason = "order"): Promise<ProductSnapshot> {
    assertPositiveInt(amount, "amount");
    return this.adjust(sku, -amount, reason);
  }

  private adjust(sku: string, delta: number, reason: string): Promise<ProductSnapshot> {
    return retryOnConflict(async () => {
      const current = await this.products.getBySku(sku);
      const quantity = current.quantity + delta;
      // Re-checked on every attempt: stock that was there on attempt 1 may be gone by attempt 2.
      if (quantity < 0) throw new InsufficientStockError(sku, -delta, current.quantity);
      return this.products.applyVersioned(sku, current.version, { quantity, delta, reason });
    }, this.retry);
  }
}

function assertNonNegativeInt(value: number, name: string): void {
  if (!Number.isInteger(value) || value < 0) {
    throw new ValidationError(`${name} must be a non-negative integer, got ${value}`);
  }
}

function assertPositiveInt(value: number, name: string): void {
  if (!Number.isInteger(value) || value <= 0) {
    throw new ValidationError(`${name} must be a positive integer, got ${value}`);
  }
}
