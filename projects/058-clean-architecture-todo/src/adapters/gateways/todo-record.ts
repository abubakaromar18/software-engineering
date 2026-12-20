import { Title, Todo, todoId, type TodoStatus } from "../../domain/index.js";

/**
 * The persisted shape of a todo: JSON-safe primitives only.
 *
 * Keeping this separate from the entity means the storage format can evolve
 * (rename a column, add a version field) without touching business rules,
 * and the entity never grows `toJSON` or ORM decorators.
 */
export interface TodoRecord {
  id: string;
  title: string;
  status: TodoStatus;
  createdAt: string;
  dueDate: string | null;
  completedAt: string | null;
}

export function toRecord(todo: Todo): TodoRecord {
  const s = todo.snapshot();
  return {
    id: s.id,
    title: s.title.value,
    status: s.status,
    createdAt: s.createdAt.toISOString(),
    dueDate: s.dueDate?.toISOString() ?? null,
    completedAt: s.completedAt?.toISOString() ?? null,
  };
}

export function fromRecord(record: TodoRecord): Todo {
  return Todo.restore({
    id: todoId(record.id),
    title: Title.of(record.title),
    status: record.status,
    createdAt: new Date(record.createdAt),
    dueDate: record.dueDate === null ? null : new Date(record.dueDate),
    completedAt: record.completedAt === null ? null : new Date(record.completedAt),
  });
}
