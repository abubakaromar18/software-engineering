import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["test/**/*.test.ts"],
    environment: "node",
    // The architecture test boots ESLint with the TypeScript parser, which is slow on first load.
    testTimeout: 30_000,
  },
});
