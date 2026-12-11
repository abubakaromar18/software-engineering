import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["test/**/*.test.ts"],
    coverage: {
      provider: "v8",
      include: ["src/**/*.ts"],
      // Process entry points: bootstrapping and console output only.
      exclude: ["src/main.ts", "src/demo.ts"],
    },
  },
});
