import type { NewReview } from "./data/types.js";

/** Mirrors the schema's `UserError` type. */
export interface UserError {
  readonly field: string[];
  readonly message: string;
  readonly code: "NOT_FOUND" | "INVALID";
}

export const REVIEW_LIMITS = {
  minRating: 1,
  maxRating: 5,
  maxBodyLength: 2_000,
  maxReviewerLength: 40,
} as const;

/**
 * Business-rule validation for a new review. The schema already guarantees
 * types and presence; this checks ranges and content. Every problem is
 * reported at once (not just the first) so a form can highlight all fields.
 * Returns the cleaned input (trimmed strings) alongside any errors.
 */
export function validateReview(input: NewReview): { value: NewReview; errors: UserError[] } {
  const value: NewReview = {
    albumId: input.albumId,
    rating: input.rating,
    body: input.body.trim(),
    reviewer: input.reviewer.trim(),
  };
  const errors: UserError[] = [];
  const invalid = (field: string, message: string): void => {
    errors.push({ field: ["input", field], message, code: "INVALID" });
  };

  const { minRating, maxRating, maxBodyLength, maxReviewerLength } = REVIEW_LIMITS;
  if (!Number.isInteger(value.rating) || value.rating < minRating || value.rating > maxRating) {
    invalid("rating", `Rating must be a whole number from ${minRating} to ${maxRating}.`);
  }
  if (value.body.length === 0) {
    invalid("body", "Review body must not be empty.");
  } else if (value.body.length > maxBodyLength) {
    invalid("body", `Review body must be at most ${maxBodyLength} characters.`);
  }
  if (value.reviewer.length === 0) {
    invalid("reviewer", "Reviewer name must not be empty.");
  } else if (value.reviewer.length > maxReviewerLength) {
    invalid("reviewer", `Reviewer name must be at most ${maxReviewerLength} characters.`);
  }
  return { value, errors };
}
