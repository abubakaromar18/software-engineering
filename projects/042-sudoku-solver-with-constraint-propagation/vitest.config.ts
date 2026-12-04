import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["test/**/*.test.ts"],
    coverage: {
      provider: "v8",
      include: ["src/**/*.ts"],
      // Thin entry points: DOM wiring and process bootstrapping.
      exclude: ["src/cli.ts", "src/web/app.ts", "src/server/main.ts", "src/core/index.ts"],
    },
  },
});
