import { toDto, type TodoDto } from "../dto.js";
import type { Clock, TodoRepository } from "../ports/index.js";
import { loadTodo, type UseCase } from "./use-case.js";

export interface TodoIdInput {
  readonly id: string;
}

export class CompleteTodo implements UseCase<TodoIdInput, TodoDto> {
  constructor(
    private readonly repository: TodoRepository,
    private readonly clock: Clock,
  ) {}

  async execute(input: TodoIdInput): Promise<TodoDto> {
    const todo = await loadTodo(this.repository, input.id);
    const now = this.clock.now();
    todo.complete(now);
    await this.repository.save(todo);
    return toDto(todo, now);
  }
}

export class ReopenTodo implements UseCase<TodoIdInput, TodoDto> {
  constructor(
    private readonly repository: TodoRepository,
    private readonly clock: Clock,
  ) {}

  async execute(input: TodoIdInput): Promise<TodoDto> {
    const todo = await loadTodo(this.repository, input.id);
    todo.reopen();
    await this.repository.save(todo);
    return toDto(todo, this.clock.now());
  }
}
