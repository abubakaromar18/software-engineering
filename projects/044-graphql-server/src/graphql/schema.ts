import { readFileSync } from "node:fs";

/**
 * The SDL file is the source of truth. It sits next to `src/` and `dist/`, so
 * the same relative URL works for `tsx`/vitest and for the compiled build.
 */
const schemaUrl = new URL("../../schema/schema.graphql", import.meta.url);

export const typeDefs: string = readFileSync(schemaUrl, "utf8");
