import { randomUUID } from "node:crypto";
import type { Clock, IdGenerator } from "../application/index.js";
import { todoId } from "../domain/index.js";

/** Real-world implementations of the application's Clock and IdGenerator ports. */

export const systemClock: Clock = {
  now: () => new Date(),
};

export const uuidGenerator: IdGenerator = {
  // Eight hex characters is plenty for a personal list and easy to type in the CLI.
  next: () => todoId(randomUUID().slice(0, 8)),
};
