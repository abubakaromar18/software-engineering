import { InvalidTransitionError, ValidationError } from "./errors.js";
import { Title } from "./title.js";

/** Branded string so a plain string can't be passed where an id is expected. */
export type TodoId = string & { readonly __brand: "TodoId" };

export function todoId(raw: string): TodoId {
  if (raw.trim().length === 0) {
    throw new ValidationError("Todo id must not be empty");
  }
  return raw as TodoId;
}

export type TodoStatus = "open" | "completed";

/** Everything needed to rebuild a Todo from storage. */
export interface TodoSnapshot {
  readonly id: TodoId;
  readonly title: Title;
  readonly status: TodoStatus;
  readonly createdAt: Date;
  readonly dueDate: Date | null;
  readonly completedAt: Date | null;
}

/**
 * The Todo entity: identity plus the business rules that hold for every
 * application that might use it.
 *
 * It knows nothing about persistence, HTTP or the current time. Anything
 * time-dependent takes the instant as an argument, which keeps the entity
 * deterministic and trivially testable.
 */
export class Todo {
  private constructor(
    readonly id: TodoId,
    private _title: Title,
    private _status: TodoStatus,
    readonly createdAt: Date,
    private _dueDate: Date | null,
    private _completedAt: Date | null,
  ) {}

  /** Create a brand-new, open todo. */
  static create(params: {
    id: TodoId;
    title: Title;
    createdAt: Date;
    dueDate?: Date | null;
  }): Todo {
    const dueDate = params.dueDate ?? null;
    if (dueDate !== null && dueDate.getTime() < startOfDay(params.createdAt).getTime()) {
      throw new ValidationError("Due date must not be in the past");
    }
    return new Todo(params.id, params.title, "open", params.createdAt, dueDate, null);
  }

  /**
   * Rebuild a todo that already exists. Creation-time rules (such as the due
   * date not being in the past) are deliberately not re-checked: a todo that
   * was valid when created stays loadable after its due date passes.
   */
  static restore(snapshot: TodoSnapshot): Todo {
    if ((snapshot.status === "completed") !== (snapshot.completedAt !== null)) {
      throw new ValidationError("completedAt must be set exactly when the todo is completed");
    }
    return new Todo(
      snapshot.id,
      snapshot.title,
      snapshot.status,
      snapshot.createdAt,
      snapshot.dueDate,
      snapshot.completedAt,
    );
  }

  get title(): Title {
    return this._title;
  }

  get status(): TodoStatus {
    return this._status;
  }

  get dueDate(): Date | null {
    return this._dueDate;
  }

  get completedAt(): Date | null {
    return this._completedAt;
  }

  get isCompleted(): boolean {
    return this._status === "completed";
  }

  complete(at: Date): void {
    if (this.isCompleted) {
      throw new InvalidTransitionError(`Todo ${this.id} is already completed`);
    }
    this._status = "completed";
    this._completedAt = at;
  }

  reopen(): void {
    if (!this.isCompleted) {
      throw new InvalidTransitionError(`Todo ${this.id} is not completed`);
    }
    this._status = "open";
    this._completedAt = null;
  }

  rename(title: Title): void {
    if (this.isCompleted) {
      throw new InvalidTransitionError("A completed todo cannot be renamed; reopen it first");
    }
    this._title = title;
  }

  /** A todo is overdue when it is still open after the end of its due day. */
  isOverdue(now: Date): boolean {
    if (this.isCompleted || this._dueDate === null) {
      return false;
    }
    return now.getTime() >= startOfDay(this._dueDate).getTime() + DAY_MS;
  }

  snapshot(): TodoSnapshot {
    return {
      id: this.id,
      title: this._title,
      status: this._status,
      createdAt: this.createdAt,
      dueDate: this._dueDate,
      completedAt: this._completedAt,
    };
  }
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** Due dates are calendar days; this service treats every day in UTC. */
function startOfDay(date: Date): Date {
  return new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()));
}
