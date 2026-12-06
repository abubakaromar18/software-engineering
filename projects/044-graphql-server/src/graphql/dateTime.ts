import { GraphQLError, GraphQLScalarType, Kind } from "graphql";

/**
 * `DateTime` scalar: `Date` inside the server, ISO-8601 string on the wire.
 * All three directions are implemented so the scalar also works as an
 * argument, whether inline in the query (parseLiteral) or a variable (parseValue).
 */
export const DateTimeScalar = new GraphQLScalarType<Date, string>({
  name: "DateTime",
  description: "An ISO-8601 timestamp in UTC.",
  serialize(value) {
    if (value instanceof Date && !Number.isNaN(value.getTime())) return value.toISOString();
    throw new GraphQLError("DateTime cannot represent a non-Date value");
  },
  parseValue(value) {
    return parseIso(value);
  },
  parseLiteral(ast) {
    if (ast.kind !== Kind.STRING) {
      throw new GraphQLError("DateTime literals must be strings", { nodes: ast });
    }
    return parseIso(ast.value);
  },
});

function parseIso(value: unknown): Date {
  if (typeof value === "string") {
    const date = new Date(value);
    if (!Number.isNaN(date.getTime())) return date;
  }
  throw new GraphQLError(`DateTime must be an ISO-8601 string, got ${JSON.stringify(value)}`);
}
