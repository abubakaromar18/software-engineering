import type { AddTodo } from "./use-cases/add-todo.js";
import type { CompleteTodo, ReopenTodo } from "./use-cases/change-status.js";
import type { ListTodos } from "./use-cases/list-todos.js";
import type { RemoveTodo } from "./use-cases/remove-todo.js";
import type { RenameTodo } from "./use-cases/rename-todo.js";

export { ApplicationError, TodoNotFoundError } from "./errors.js";
export type { TodoDto } from "./dto.js";
export type { Clock, IdGenerator, TodoRepository } from "./ports/index.js";
export type { UseCase } from "./use-cases/use-case.js";
export { AddTodo, type AddTodoInput } from "./use-cases/add-todo.js";
export { CompleteTodo, ReopenTodo, type TodoIdInput } from "./use-cases/change-status.js";
export { RenameTodo, type RenameTodoInput } from "./use-cases/rename-todo.js";
export { RemoveTodo } from "./use-cases/remove-todo.js";
export {
  ListTodos,
  TODO_FILTERS,
  type ListTodosInput,
  type TodoFilter,
  type TodoListDto,
} from "./use-cases/list-todos.js";

/** The full set of interactors, as wired up by the composition root. */
export interface TodoUseCases {
  readonly add: AddTodo;
  readonly complete: CompleteTodo;
  readonly reopen: ReopenTodo;
  readonly rename: RenameTodo;
  readonly remove: RemoveTodo;
  readonly list: ListTodos;
}
