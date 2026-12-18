import { describe, expect, it, vi } from "vitest";
import { OptimisticLockError, ProductNotFoundError } from "../src/errors.js";
import { retryOnConflict } from "../src/retry.js";

const conflict = () => new OptimisticLockError("SKU-1", 0, 1);

describe("retryOnConflict", () => {
  it("returns the first successful result", async () => {
    const op = vi.fn().mockRejectedValueOnce(conflict()).mockResolvedValueOnce("ok");
    const result = await retryOnConflict(op, { maxAttempts: 3, baseDelayMs: 1, maxDelayMs: 10, sleep: async () => {} });
    expect(result).toBe("ok");
    expect(op).toHaveBeenCalledTimes(2);
    expect(op.mock.calls.map((c) => c[0])).toEqual([1, 2]);
  });

  it("gives up after maxAttempts and rethrows the last conflict", async () => {
    const op = vi.fn().mockRejectedValue(conflict());
    await expect(
      retryOnConflict(op, { maxAttempts: 4, baseDelayMs: 1, maxDelayMs: 10, sleep: async () => {} }),
    ).rejects.toBeInstanceOf(OptimisticLockError);
    expect(op).toHaveBeenCalledTimes(4);
  });

  it("does not retry errors other than optimistic-lock conflicts", async () => {
    const op = vi.fn().mockRejectedValue(new ProductNotFoundError("SKU-1"));
    await expect(
      retryOnConflict(op, { maxAttempts: 5, baseDelayMs: 1, maxDelayMs: 10, sleep: async () => {} }),
    ).rejects.toBeInstanceOf(ProductNotFoundError);
    expect(op).toHaveBeenCalledTimes(1);
  });

  it("backs off exponentially with full jitter, capped at maxDelayMs", async () => {
    const delays: number[] = [];
    const onRetry = vi.fn();
    const op = vi.fn().mockRejectedValue(conflict());
    await expect(
      retryOnConflict(op, {
        maxAttempts: 6,
        baseDelayMs: 10,
        maxDelayMs: 50,
        random: () => 0.999,
        sleep: async (ms) => void delays.push(ms),
        onRetry,
      }),
    ).rejects.toThrow();
    // ceilings: 10, 20, 40, 50 (capped), 50; random ~1 picks just under each ceiling
    expect(delays).toEqual([9, 19, 39, 49, 49]);
    expect(onRetry).toHaveBeenCalledTimes(5);
  });
});
