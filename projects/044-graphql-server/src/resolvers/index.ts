import { DateTimeScalar } from "../graphql/dateTime.js";
import { Album, Artist, Review, Track } from "./entities.js";
import { Mutation } from "./mutation.js";
import { Query } from "./query.js";

/**
 * The resolver map handed to Apollo. Enum values (Genre, UserErrorCode) are
 * stored as their SDL names, so they need no mapping here.
 */
export const resolvers = {
  DateTime: DateTimeScalar,
  Query,
  Mutation,
  Artist,
  Album,
  Track,
  Review,
};
