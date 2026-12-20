import type { TodoDto, TodoListDto } from "../../application/index.js";

/**
 * Presenters turn use-case output into the shape a particular delivery
 * mechanism wants. The use cases don't know whether they are feeding JSON to
 * a browser or text to a terminal; adding a third format means adding a
 * presenter, not editing an interactor.
 */

export interface TodoViewModel {
  id: string;
  title: string;
  done: boolean;
  overdue: boolean;
  /** Calendar day, `YYYY-MM-DD`, or null. */
  due: string | null;
  createdAt: string;
  completedAt: string | null;
}

export interface TodoListViewModel {
  items: TodoViewModel[];
  summary: { open: number; completed: number; overdue: number };
}

export const jsonPresenter = {
  todo(dto: TodoDto): TodoViewModel {
    return {
      id: dto.id,
      title: dto.title,
      done: dto.status === "completed",
      overdue: dto.overdue,
      due: dto.dueDate === null ? null : formatDay(dto.dueDate),
      createdAt: dto.createdAt.toISOString(),
      completedAt: dto.completedAt?.toISOString() ?? null,
    };
  },

  list(dto: TodoListDto): TodoListViewModel {
    return {
      items: dto.items.map((item) => jsonPresenter.todo(item)),
      summary: { ...dto.counts },
    };
  },
};

export const textPresenter = {
  todo(dto: TodoDto): string {
    const box = dto.status === "completed" ? "[x]" : "[ ]";
    const due = dto.dueDate === null ? "" : ` (due ${formatDay(dto.dueDate)})`;
    const flag = dto.overdue ? " !overdue" : "";
    return `${box} ${dto.title}${due}${flag}  #${dto.id}`;
  },

  list(dto: TodoListDto): string {
    const { open, completed, overdue } = dto.counts;
    const summary = `${open} open, ${completed} completed, ${overdue} overdue`;
    if (dto.items.length === 0) {
      return `No todos to show. (${summary})`;
    }
    return [...dto.items.map((item) => textPresenter.todo(item)), "", summary].join("\n");
  },
};

function formatDay(date: Date): string {
  return date.toISOString().slice(0, 10);
}
