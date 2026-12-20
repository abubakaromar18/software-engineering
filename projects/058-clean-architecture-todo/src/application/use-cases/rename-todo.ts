import { Title } from "../../domain/index.js";
import { toDto, type TodoDto } from "../dto.js";
import type { Clock, TodoRepository } from "../ports/index.js";
import { loadTodo, type UseCase } from "./use-case.js";

export interface RenameTodoInput {
  readonly id: string;
  readonly title: string;
}

export class RenameTodo implements UseCase<RenameTodoInput, TodoDto> {
  constructor(
    private readonly repository: TodoRepository,
    private readonly clock: Clock,
  ) {}

  async execute(input: RenameTodoInput): Promise<TodoDto> {
    // Validate the new title before touching storage: cheap failures first.
    const title = Title.of(input.title);
    const todo = await loadTodo(this.repository, input.id);
    todo.rename(title);
    await this.repository.save(todo);
    return toDto(todo, this.clock.now());
  }
}
