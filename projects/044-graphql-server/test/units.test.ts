import { buildSchema, Kind, parse, validate } from "graphql";
import { describe, expect, it } from "vitest";
import { DateTimeScalar } from "../src/graphql/dateTime.js";
import { depthLimit } from "../src/graphql/depthLimit.js";
import { typeDefs } from "../src/graphql/schema.js";
import { decodeCursor, encodeCursor } from "../src/pagination.js";
import { REVIEW_LIMITS, validateReview } from "../src/validation.js";

describe("cursors", () => {
  it("round-trip a keyset position", () => {
    const cursor = encodeCursor({ releaseYear: 2019, id: "al2" });
    expect(cursor).not.toContain("al2"); // opaque on the wire
    expect(decodeCursor(cursor)).toEqual({ releaseYear: 2019, id: "al2" });
  });

  it.each(["", "garbage", Buffer.from("album:x:al1").toString("base64url"), Buffer.from("user:2019:al1").toString("base64url")])(
    "reject foreign or malformed cursor %j",
    (cursor) => {
      expect(decodeCursor(cursor)).toBeNull();
    },
  );
});

describe("depthLimit", () => {
  const schema = buildSchema(typeDefs);
  const errorsFor = (query: string, max: number) =>
    validate(schema, parse(query), [depthLimit(max)]).map((e) => e.message);

  it("measures object-field depth", () => {
    expect(errorsFor("{ artists { name } }", 2)).toEqual([]);
    expect(errorsFor("{ artists { albums { title } } }", 2)).toEqual([
      "Anonymous operation has depth 3, which exceeds the maximum of 2",
    ]);
  });

  it("follows named and inline fragments", () => {
    const query = `
      query Deep { artists { ...A } }
      fragment A on Artist { albums { ... on Album { artist { name } } } }
    `;
    expect(errorsFor(query, 3)).toEqual(["'Deep' has depth 4, which exceeds the maximum of 3"]);
    expect(errorsFor(query, 4)).toEqual([]);
  });

  it("ignores introspection fields", () => {
    expect(errorsFor("{ __schema { types { fields { type { name } } } } }", 1)).toEqual([]);
  });
});

describe("DateTime scalar", () => {
  const date = new Date("2024-01-10T12:00:00.000Z");

  it("serializes Dates to ISO strings", () => {
    expect(DateTimeScalar.serialize(date)).toBe("2024-01-10T12:00:00.000Z");
    expect(() => DateTimeScalar.serialize("2024-01-10")).toThrow();
  });

  it("parses variables and literals", () => {
    expect(DateTimeScalar.parseValue("2024-01-10T12:00:00Z")).toEqual(date);
    expect(DateTimeScalar.parseLiteral({ kind: Kind.STRING, value: "2024-01-10T12:00:00Z" })).toEqual(date);
    expect(() => DateTimeScalar.parseValue("not a date")).toThrow("ISO-8601");
    expect(() => DateTimeScalar.parseLiteral({ kind: Kind.INT, value: "5" })).toThrow("strings");
  });
});

describe("validateReview", () => {
  const valid = { albumId: "al1", rating: 4, body: "  Great  ", reviewer: " sam " };

  it("trims strings and accepts valid input", () => {
    expect(validateReview(valid)).toEqual({
      value: { albumId: "al1", rating: 4, body: "Great", reviewer: "sam" },
      errors: [],
    });
  });

  it("reports every invalid field at once", () => {
    const { errors } = validateReview({ albumId: "al1", rating: 6, body: "   ", reviewer: "" });
    expect(errors.map((e) => e.field.join("."))).toEqual(["input.rating", "input.body", "input.reviewer"]);
    expect(errors.every((e) => e.code === "INVALID")).toBe(true);
  });

  it("enforces length limits", () => {
    const { errors } = validateReview({
      ...valid,
      body: "x".repeat(REVIEW_LIMITS.maxBodyLength + 1),
      reviewer: "y".repeat(REVIEW_LIMITS.maxReviewerLength + 1),
    });
    expect(errors.map((e) => e.field[1])).toEqual(["body", "reviewer"]);
  });
});
