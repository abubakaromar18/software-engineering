/**
 * Domain errors. Each one maps to a distinct, actionable outcome for a caller
 * (an HTTP layer would map them to 404, 409, 422 and 400 respectively).
 */

export class InventoryError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class ProductNotFoundError extends InventoryError {
  constructor(readonly sku: string) {
    super(`Product ${sku} does not exist`);
  }
}

/**
 * Raised when a write names a version that is no longer current: someone else
 * changed the row after the caller read it. Carrying both versions lets a
 * client show "this item changed while you were editing" and refetch.
 */
export class OptimisticLockError extends InventoryError {
  constructor(
    readonly sku: string,
    readonly expectedVersion: number,
    readonly actualVersion: number,
  ) {
    super(
      `Product ${sku} was modified concurrently: expected version ${expectedVersion}, found ${actualVersion}`,
    );
  }
}

export class InsufficientStockError extends InventoryError {
  constructor(
    readonly sku: string,
    readonly requested: number,
    readonly available: number,
  ) {
    super(`Product ${sku} has ${available} in stock, cannot remove ${requested}`);
  }
}

export class ValidationError extends InventoryError {}
