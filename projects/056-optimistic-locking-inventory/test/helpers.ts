import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createPrismaClient, type PrismaClient } from "../src/db.js";
import { applyMigrations } from "../src/schema-bootstrap.js";

const migrationsDir = fileURLToPath(new URL("../prisma/migrations", import.meta.url));

export interface TestDb {
  prisma: PrismaClient;
  dispose: () => Promise<void>;
}

/** A fresh, fully migrated SQLite database in a temp directory. */
export function createTestDb(): TestDb {
  const dir = mkdtempSync(join(tmpdir(), "inventory-test-"));
  const file = join(dir, "test.db");
  applyMigrations(file, migrationsDir);
  const prisma = createPrismaClient(`file:${file}`);
  return {
    prisma,
    dispose: async () => {
      await prisma.$disconnect();
      rmSync(dir, { recursive: true, force: true });
    },
  };
}

/** Retry settings with no real waiting, so conflict tests stay fast. */
export const instantRetry = { maxAttempts: 50, baseDelayMs: 0, maxDelayMs: 0, sleep: async () => {} };
