import { RecordStoreTodoRepository, type RecordStore } from "../adapters/index.js";
import {
  AddTodo,
  CompleteTodo,
  ListTodos,
  RemoveTodo,
  RenameTodo,
  ReopenTodo,
  type Clock,
  type IdGenerator,
  type TodoUseCases,
} from "../application/index.js";
import { systemClock, uuidGenerator } from "./system.js";

export interface Dependencies {
  readonly store: RecordStore;
  readonly clock?: Clock;
  readonly ids?: IdGenerator;
}

/**
 * The composition root: the one place that knows every concrete class and
 * wires them together. It sits in the outermost layer precisely because it
 * must depend on everything. Tests call it with fakes for clock and ids.
 */
export function composeUseCases({ store, clock = systemClock, ids = uuidGenerator }: Dependencies): TodoUseCases {
  const repository = new RecordStoreTodoRepository(store);
  return {
    add: new AddTodo(repository, clock, ids),
    complete: new CompleteTodo(repository, clock),
    reopen: new ReopenTodo(repository, clock),
    rename: new RenameTodo(repository, clock),
    remove: new RemoveTodo(repository),
    list: new ListTodos(repository, clock),
  };
}
