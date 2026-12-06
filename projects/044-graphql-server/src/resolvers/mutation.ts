import type { NewReview, ReviewRow } from "../data/types.js";
import { validateReview, type UserError } from "../validation.js";
import type { Resolver } from "./types.js";

export interface AddReviewPayload {
  review: ReviewRow | null;
  userErrors: UserError[];
}

export interface DeleteReviewPayload {
  deletedId: string | null;
  userErrors: UserError[];
}

const addReview: Resolver<unknown, { input: NewReview }, AddReviewPayload> = async (
  _,
  { input },
  { db, loaders },
) => {
  const { value, errors } = validateReview(input);
  const album = await loaders.albumById.load(value.albumId);
  if (album === null) {
    errors.unshift({
      field: ["input", "albumId"],
      message: `No album with id '${value.albumId}'.`,
      code: "NOT_FOUND",
    });
  }
  if (errors.length > 0) return { review: null, userErrors: errors };

  const review = await db.insertReview(value);
  // The album's cached review list is now stale. Clearing it means a field in
  // the mutation's selection set (e.g. `review { album { averageRating } }`)
  // reads fresh data instead of the pre-insert list.
  loaders.reviewsByAlbumId.clear(review.albumId);
  return { review, userErrors: [] };
};

const deleteReview: Resolver<unknown, { id: string }, DeleteReviewPayload> = async (
  _,
  { id },
  { db, loaders },
) => {
  const removed = await db.deleteReview(id);
  if (removed === null) {
    return {
      deletedId: null,
      userErrors: [{ field: ["id"], message: `No review with id '${id}'.`, code: "NOT_FOUND" }],
    };
  }
  loaders.reviewsByAlbumId.clear(removed.albumId);
  return { deletedId: removed.id, userErrors: [] };
};

export const Mutation = { addReview, deleteReview };
