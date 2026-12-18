import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import Database from "better-sqlite3";

/**
 * Applies the checked-in Prisma migrations to a SQLite file, in folder order.
 *
 * In a normal deployment `prisma migrate deploy` does this. This helper exists
 * so tests and the demo can build a throwaway database without Prisma's native
 * schema-engine binary, and it runs exactly the same SQL that migrate would,
 * which keeps the migration files themselves under test.
 */
export function applyMigrations(sqliteFile: string, migrationsDir: string): void {
  const db = new Database(sqliteFile);
  try {
    const folders = readdirSync(migrationsDir, { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .map((entry) => entry.name)
      .sort();
    for (const folder of folders) {
      db.exec(readFileSync(join(migrationsDir, folder, "migration.sql"), "utf8"));
    }
  } finally {
    db.close();
  }
}
