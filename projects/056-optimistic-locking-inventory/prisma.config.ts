import { defineConfig } from "prisma/config";

// Prisma 7 reads connection settings from here rather than from schema.prisma.
export default defineConfig({
  schema: "prisma/schema.prisma",
  migrations: { path: "prisma/migrations" },
  datasource: { url: process.env.DATABASE_URL ?? "file:./inventory.db" },
});
