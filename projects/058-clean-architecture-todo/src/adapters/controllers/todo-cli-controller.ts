import { TodoNotFoundError, type TodoUseCases } from "../../application/index.js";
import { DomainError } from "../../domain/index.js";
import { textPresenter } from "../presenters/todo-presenter.js";
import { BadRequestError } from "./http.js";
import { parseDay, parseFilter } from "./input.js";

export interface CliResult {
  readonly exitCode: number;
  readonly output: string;
}

export const CLI_USAGE = `Usage: todo <command> [arguments]

Commands:
  add <title...> [--due YYYY-MM-DD]   Add a todo
  list [all|open|completed|overdue]   List todos (default: all)
  done <id>                           Mark a todo completed
  reopen <id>                         Reopen a completed todo
  rename <id> <title...>              Change a todo's title
  rm <id>                             Delete a todo
  help                                Show this message`;

/**
 * Command-line controller: the second delivery mechanism over the same use
 * cases. It takes argv and returns text plus an exit code, so it can be
 * tested without spawning a process or capturing stdout.
 */
export class TodoCliController {
  constructor(private readonly useCases: TodoUseCases) {}

  async run(argv: readonly string[]): Promise<CliResult> {
    const [command, ...args] = argv;
    try {
      switch (command) {
        case "add":
          return ok(textPresenter.todo(await this.useCases.add.execute(parseAddArgs(args))));
        case "list":
          return ok(textPresenter.list(await this.useCases.list.execute({ filter: parseFilter(args[0]) })));
        case "done":
          return ok(textPresenter.todo(await this.useCases.complete.execute({ id: requireId(args) })));
        case "reopen":
          return ok(textPresenter.todo(await this.useCases.reopen.execute({ id: requireId(args) })));
        case "rename":
          return ok(
            textPresenter.todo(
              await this.useCases.rename.execute({ id: requireId(args), title: args.slice(1).join(" ") }),
            ),
          );
        case "rm":
          await this.useCases.remove.execute({ id: requireId(args) });
          return ok("Removed.");
        case undefined:
        case "help":
        case "--help":
          return ok(CLI_USAGE);
        default:
          return { exitCode: 2, output: `Unknown command "${command}"\n\n${CLI_USAGE}` };
      }
    } catch (err) {
      if (err instanceof BadRequestError) {
        return { exitCode: 2, output: `error: ${err.message}` };
      }
      if (err instanceof DomainError || err instanceof TodoNotFoundError) {
        return { exitCode: 1, output: `error: ${err.message}` };
      }
      throw err;
    }
  }
}

function ok(output: string): CliResult {
  return { exitCode: 0, output };
}

function requireId(args: readonly string[]): string {
  const id = args[0];
  if (id === undefined) {
    throw new BadRequestError("Missing todo id");
  }
  return id;
}

function parseAddArgs(args: readonly string[]): { title: string; dueDate: Date | null } {
  const words: string[] = [];
  let dueDate: Date | null = null;
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--due") {
      const value = args[++i];
      if (value === undefined) {
        throw new BadRequestError("--due needs a date (YYYY-MM-DD)");
      }
      dueDate = parseDay(value);
    } else {
      words.push(args[i]!);
    }
  }
  return { title: words.join(" "), dueDate };
}
