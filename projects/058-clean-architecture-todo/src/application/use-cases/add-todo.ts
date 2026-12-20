import { Title, Todo } from "../../domain/index.js";
import { toDto, type TodoDto } from "../dto.js";
import type { Clock, IdGenerator, TodoRepository } from "../ports/index.js";
import type { UseCase } from "./use-case.js";

export interface AddTodoInput {
  readonly title: string;
  readonly dueDate?: Date | null;
}

export class AddTodo implements UseCase<AddTodoInput, TodoDto> {
  constructor(
    private readonly repository: TodoRepository,
    private readonly clock: Clock,
    private readonly ids: IdGenerator,
  ) {}

  async execute(input: AddTodoInput): Promise<TodoDto> {
    const now = this.clock.now();
    const todo = Todo.create({
      id: this.ids.next(),
      title: Title.of(input.title),
      createdAt: now,
      dueDate: input.dueDate ?? null,
    });
    await this.repository.save(todo);
    return toDto(todo, now);
  }
}
