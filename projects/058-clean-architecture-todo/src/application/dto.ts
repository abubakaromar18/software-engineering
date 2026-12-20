import type { Todo, TodoStatus } from "../domain/index.js";

/**
 * Output data crossing the use-case boundary.
 *
 * Use cases never hand entities to outer layers: a controller or presenter
 * holding a live `Todo` could call `complete()` on it and bypass the use case.
 * DTOs are plain, immutable data with primitives only.
 */
export interface TodoDto {
  readonly id: string;
  readonly title: string;
  readonly status: TodoStatus;
  readonly createdAt: Date;
  readonly dueDate: Date | null;
  readonly completedAt: Date | null;
  readonly overdue: boolean;
}

export function toDto(todo: Todo, now: Date): TodoDto {
  return Object.freeze({
    id: todo.id,
    title: todo.title.value,
    status: todo.status,
    createdAt: todo.createdAt,
    dueDate: todo.dueDate,
    completedAt: todo.completedAt,
    overdue: todo.isOverdue(now),
  });
}
