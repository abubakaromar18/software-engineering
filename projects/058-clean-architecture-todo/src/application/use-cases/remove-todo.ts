import { todoId } from "../../domain/index.js";
import { TodoNotFoundError } from "../errors.js";
import type { TodoRepository } from "../ports/index.js";
import type { TodoIdInput } from "./change-status.js";
import type { UseCase } from "./use-case.js";

export class RemoveTodo implements UseCase<TodoIdInput, void> {
  constructor(private readonly repository: TodoRepository) {}

  async execute(input: TodoIdInput): Promise<void> {
    const deleted = await this.repository.delete(todoId(input.id));
    if (!deleted) {
      throw new TodoNotFoundError(input.id);
    }
  }
}
