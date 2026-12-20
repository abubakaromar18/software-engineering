import type { Todo } from "../../domain/index.js";
import { toDto, type TodoDto } from "../dto.js";
import type { Clock, TodoRepository } from "../ports/index.js";
import type { UseCase } from "./use-case.js";

export const TODO_FILTERS = ["all", "open", "completed", "overdue"] as const;
export type TodoFilter = (typeof TODO_FILTERS)[number];

export interface ListTodosInput {
  readonly filter?: TodoFilter;
}

export interface TodoListDto {
  readonly items: readonly TodoDto[];
  readonly counts: { readonly open: number; readonly completed: number; readonly overdue: number };
}

/**
 * Lists todos in a stable, useful order: open before completed, then by due
 * date (undated last), then oldest first. Ordering is a business decision, so
 * it lives here rather than in a SQL ORDER BY or a UI sort.
 */
export class ListTodos implements UseCase<ListTodosInput, TodoListDto> {
  constructor(
    private readonly repository: TodoRepository,
    private readonly clock: Clock,
  ) {}

  async execute(input: ListTodosInput): Promise<TodoListDto> {
    const now = this.clock.now();
    const all = await this.repository.findAll();
    const matches = FILTERS[input.filter ?? "all"];

    const items = all
      .filter((todo) => matches(todo, now))
      .sort(byListOrder)
      .map((todo) => toDto(todo, now));

    return {
      items,
      counts: {
        open: all.filter((t) => !t.isCompleted).length,
        completed: all.filter((t) => t.isCompleted).length,
        overdue: all.filter((t) => t.isOverdue(now)).length,
      },
    };
  }
}

const FILTERS: Record<TodoFilter, (todo: Todo, now: Date) => boolean> = {
  all: () => true,
  open: (todo) => !todo.isCompleted,
  completed: (todo) => todo.isCompleted,
  overdue: (todo, now) => todo.isOverdue(now),
};

function byListOrder(a: Todo, b: Todo): number {
  if (a.isCompleted !== b.isCompleted) {
    return a.isCompleted ? 1 : -1;
  }
  const dueA = a.dueDate?.getTime() ?? Number.POSITIVE_INFINITY;
  const dueB = b.dueDate?.getTime() ?? Number.POSITIVE_INFINITY;
  if (dueA !== dueB) {
    return dueA - dueB;
  }
  return a.createdAt.getTime() - b.createdAt.getTime();
}
