import type { Todo, TodoId } from "../../domain/index.js";

/**
 * Output ports: interfaces the use cases need, owned by the application layer
 * and implemented further out. This is the dependency inversion that lets the
 * dependency rule hold while data still flows to a database and back.
 */

export interface TodoRepository {
  findById(id: TodoId): Promise<Todo | null>;
  findAll(): Promise<Todo[]>;
  /** Insert or replace. */
  save(todo: Todo): Promise<void>;
  /** Returns false when nothing was deleted. */
  delete(id: TodoId): Promise<boolean>;
}

export interface Clock {
  now(): Date;
}

export interface IdGenerator {
  next(): TodoId;
}
