import { todoId, type Todo } from "../../domain/index.js";
import { TodoNotFoundError } from "../errors.js";
import type { TodoRepository } from "../ports/index.js";

/** The input boundary every interactor implements. */
export interface UseCase<Input, Output> {
  execute(input: Input): Promise<Output>;
}

/** Load a todo or fail with the application's not-found error. */
export async function loadTodo(repository: TodoRepository, rawId: string): Promise<Todo> {
  const todo = await repository.findById(todoId(rawId));
  if (todo === null) {
    throw new TodoNotFoundError(rawId);
  }
  return todo;
}
