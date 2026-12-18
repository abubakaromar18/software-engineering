import { PrismaBetterSqlite3 } from "@prisma/adapter-better-sqlite3";
import { PrismaClient } from "./generated/prisma/client.js";

/**
 * Builds a Prisma client over SQLite using Prisma 7's driver-adapter runtime
 * (no native query engine). Swapping to Postgres means swapping the adapter
 * and the datasource provider; the repository code does not change.
 */
export function createPrismaClient(databaseUrl: string): PrismaClient {
  return new PrismaClient({ adapter: new PrismaBetterSqlite3({ url: databaseUrl }) });
}

export type { PrismaClient };
