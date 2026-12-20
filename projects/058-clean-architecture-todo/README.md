# 058 · Clean Architecture Todo

A small todo service, in TypeScript, built in the four layers of Robert C. Martin's Clean Architecture: **entities, use cases, interface adapters, frameworks & drivers**. The same use cases sit behind two delivery mechanisms, a JSON HTTP API and a CLI, and two storage drivers, a JSON file and memory.

The point of the project is the **dependency rule**: *source code dependencies only point inward.* A comment in a README doesn't enforce anything, so this project ships a **custom ESLint rule** (`tools/eslint-plugin-clean-architecture`) that fails the lint run when any file imports from a layer further out than its own, or when an inner layer imports a library or Node built-in it isn't allowed to.

```text
$ npx eslint src/domain/leaky.ts
  1:1  error  Layer 'domain' must not depend on outer layer 'adapters' (import of '../adapters/index.js').
              Dependencies point inward: domain <- application <- adapters <- frameworks
  2:1  error  Layer 'domain' must not import external module 'node:http'
```

## Architecture

```mermaid
flowchart LR
  subgraph F[frameworks & drivers]
    HTTP[node:http server]
    CLI[CLI entry point]
    FS[JsonFileRecordStore<br/>node:fs]
    ROOT[composition root<br/>config · clock · ids]
  end
  subgraph A[interface adapters]
    HC[TodoHttpController]
    CC[TodoCliController]
    P[json / text presenters]
    R[RecordStoreTodoRepository]
    RS([RecordStore port])
  end
  subgraph U[application · use cases]
    UC[AddTodo · CompleteTodo · ReopenTodo<br/>RenameTodo · RemoveTodo · ListTodos]
    PORTS([TodoRepository · Clock · IdGenerator ports])
  end
  subgraph D[domain · entities]
    T[Todo · Title · DomainError]
  end
  HTTP --> HC
  CLI --> CC
  HC --> UC
  CC --> UC
  HC --> P
  CC --> P
  UC --> T
  UC --> PORTS
  R -. implements .-> PORTS
  R --> RS
  FS -. implements .-> RS
  ROOT --> R
  ROOT --> UC
```

Every solid arrow points toward the domain. The two dotted arrows are where **dependency inversion** comes in: the use cases need storage, but rather than importing a repository they declare the `TodoRepository` interface themselves, and an outer layer implements it. The same trick happens again one layer out: the repository adapter declares `RecordStore`, and the file-system driver in the frameworks layer implements it.

| Layer | Folder | Contains | May import |
|---|---|---|---|
| Entities | `src/domain` | `Todo`, `Title` value object, domain errors | itself only, no packages |
| Use cases | `src/application` | one interactor per use case, ports, DTOs | domain, no packages |
| Interface adapters | `src/adapters` | HTTP + CLI controllers, presenters, repository, in-memory store | application, domain, no packages |
| Frameworks & drivers | `src/frameworks` | `node:http` server, `node:fs` store, env config, system clock/UUIDs, composition root, entry points | anything |

The allowed imports are written down once, as data, in `eslint.config.ts`:

```ts
export const architecture = {
  sourceRoot: "src",
  layers: [
    { name: "domain", allowExternal: false },
    { name: "application", allowExternal: false },
    { name: "adapters", allowExternal: false },
    { name: "frameworks", allowExternal: true },
  ],
};
```

### A request, end to end

`POST /todos {"title":"Plan sprint","due":"2026-12-21"}`

1. **frameworks/http/server.ts** reads the socket, enforces a body-size limit, parses JSON and builds a framework-neutral `HttpRequest`.
2. **adapters/controllers/todo-http-controller.ts** matches the route, checks the *shape* of the input (is `title` a string, is `due` a real `YYYY-MM-DD` day) and calls `AddTodo.execute({ title, dueDate })`.
3. **application/use-cases/add-todo.ts** asks the `Clock` and `IdGenerator` ports for the time and an id, builds the entity, saves it through `TodoRepository` and returns a frozen `TodoDto`.
4. **domain/todo.ts** applies the business rules: the title is normalised and length-checked, and a due date can't be in the past.
5. Back in the controller, **jsonPresenter** turns the DTO into the wire view model (`done`, `due` as a calendar day) and failures are mapped to status codes: `ValidationError` → 400, `TodoNotFoundError` → 404, `InvalidTransitionError` → 409. Anything else is a bug and bubbles up to the server, which logs it and answers 500.

## Concepts and design decisions

- **The dependency rule, enforced.** `dependency-rule.ts` resolves every `import`, `export … from`, literal `import()` and TypeScript `import x = require()` against the file system, works out which layer the target lives in, and compares ranks. Type-only imports count too: a type is still a compile-time dependency, and an inner layer that names an outer type can't be reused without it. The rule is covered by ESLint's `RuleTester`, and a further test lints the real `src/` tree and fails on any violation, so the architecture is checked by `npm test` as well as `npm run lint`.
- **Inner layers can't use packages.** Each layer declares `allowExternal` (`true`, `false` or a list of packages). The domain and use cases are plain TypeScript with no I/O, so they're fast to test and don't break when a dependency changes. I made the adapters package-free as well, so moving from `node:http` to Express means changing one file.
- **Entities are deterministic.** `Todo` never reads the clock; `complete(at)` and `isOverdue(now)` take the time as an argument. Time comes in through the `Clock` port, so tests set it exactly (`FakeClock`) instead of mocking globals.
- **Value objects validate once.** `Title.of()` trims, collapses whitespace and checks length, and the constructor is private, so any `Title` that exists is valid.
- **`create` vs `restore`.** Creating a todo checks rules that only apply at creation, such as the due date not being in the past. Rebuilding one from storage checks only invariants, so a todo whose due date has passed can still be loaded.
- **DTOs, not entities, cross the boundary.** Use cases return frozen plain objects. If a controller held a live `Todo`, it could call `complete()` and skip the use case.
- **Presenters per delivery mechanism.** `jsonPresenter` and `textPresenter` format the same DTOs. Adding another format means adding a presenter, and the interactors don't change.
- **Two kinds of validation.** Controllers check *shape* (is it a string, is `2026-02-30` a real date). The domain checks *meaning* (empty title, due date in the past). Each kind lives in the layer that has the context for it.
- **Errors carry no transport details.** Domain and application errors have no status codes. The HTTP controller maps them to 400/404/409, and the CLI maps them to exit codes 1 and 2.
- **Composition root.** `frameworks/container.ts` is the only code that knows every concrete class. It's in the outermost layer because wiring things up means depending on all of them.
- **Lost-update protection.** The repository does read-modify-write on the whole collection, so it runs mutations one at a time on a promise chain. A test with a deliberately slow store fires 20 saves at once and checks that all of them land.
- **Crash-safe file writes.** `JsonFileRecordStore` writes to a temporary file and renames it over the original, so a crash leaves the previous version intact. The file also has a `version` field, and the store refuses a corrupt file instead of overwriting it.
- **Configuration at the edge.** Only `frameworks/config.ts` reads `process.env`. Everything further in gets plain values.

### Trade-offs

- **Ceremony.** Ports, DTOs, mappers and presenters add a lot of code for a todo list. The layering pays off when business rules are rich, there are several delivery mechanisms, or the infrastructure is likely to change. For a CRUD screen over one database it's usually too much.
- **Mapping cost.** Data is converted twice on each request (record → entity → DTO → view model). That's deliberate, because each shape belongs to a different layer, but it is overhead and code to maintain.
- **The rule works on folders.** Layers are top-level directories under `src/`. That keeps the rule simple and predictable, but moving a file into a different folder changes which rules apply to it. Tools like dependency-cruiser or Nx module boundaries can also enforce rules within a layer, such as one use case not importing another.
- **Whole-collection storage.** `RecordStore` loads and rewrites everything. That's fine for a personal list and keeps the driver tiny. A SQL-backed version would implement `TodoRepository` directly, and the use cases wouldn't change.
- **Interactor classes instead of functions.** One class per use case makes dependencies explicit and gives the composition root something to wire. Plain functions that take a dependency object would work just as well.

## Project layout

```text
src/
  domain/          todo.ts, title.ts, errors.ts
  application/     ports/, use-cases/ (add, change-status, rename, remove, list), dto.ts, errors.ts
  adapters/        controllers/ (http, cli, input parsing), presenters/, gateways/ (repository, record store, mapping)
  frameworks/      http/ (server, main), cli/ (main), persistence/ (JSON file store), config, container, system
tools/
  eslint-plugin-clean-architecture/   the dependency rule
test/
  domain/ application/ adapters/ frameworks/ architecture/ support/
eslint.config.ts   the architecture as configuration
```

## Build, run, test

Requires Node.js 20.19+.

```bash
npm install
npm test            # 77 tests: domain, use cases, adapters, file store, HTTP over real sockets, the lint rule
npm run lint        # ESLint, including clean-architecture/dependency-rule
npm run typecheck
npm run check       # all three
```

Run the API (defaults: `127.0.0.1:3000`, data in `data/todos.json`):

```bash
npm start
TODO_PORT=8080 TODO_DATA_FILE=:memory: npm start
```

| Variable | Default | Meaning |
|---|---|---|
| `TODO_HOST` | `127.0.0.1` | interface to bind |
| `TODO_PORT` | `3000` | port (0 = any free port) |
| `TODO_DATA_FILE` | `data/todos.json` | JSON file, or `:memory:` for no persistence |

### HTTP API

| Method & path | Body | Success |
|---|---|---|
| `GET /todos?filter=all\|open\|completed\|overdue` | | 200 list + summary |
| `POST /todos` | `{"title": "...", "due": "YYYY-MM-DD"}` (`due` optional) | 201 |
| `PATCH /todos/:id` | `{"title": "..."}` | 200 |
| `POST /todos/:id/complete` | | 200 |
| `POST /todos/:id/reopen` | | 200 |
| `DELETE /todos/:id` | | 204 |

```bash
$ curl -s -XPOST localhost:3000/todos -d '{"title":"Plan sprint","due":"2026-12-21"}'
{"id":"0795797d","title":"Plan sprint","done":false,"overdue":false,"due":"2026-12-21","createdAt":"2026-12-20T18:45:22.432Z","completedAt":null}

$ curl -s localhost:3000/todos
{"items":[{"id":"0795797d","title":"Plan sprint",...}],"summary":{"open":1,"completed":0,"overdue":0}}

$ curl -s -XPOST localhost:3000/todos/nope/complete
{"error":{"code":"not_found","message":"Todo nope was not found"}}
```

### CLI

```bash
$ npm run cli -- add Write the README --due 2026-12-22
[ ] Write the README (due 2026-12-22)  #91ea1df8
$ npm run cli -- add Review pull request
[ ] Review pull request  #cb943115
$ npm run cli -- done 91ea1df8
[x] Write the README (due 2026-12-22)  #91ea1df8
$ npm run cli -- list
[ ] Review pull request  #cb943115
[x] Write the README (due 2026-12-22)  #91ea1df8

1 open, 1 completed, 0 overdue
$ npm run cli -- done 91ea1df8
error: Todo 91ea1df8 is already completed        # exit code 1
```

Exit codes: `0` success, `1` a business rule refused the request, `2` usage error.

## Possible extensions

- A SQLite or Postgres `TodoRepository` in `frameworks/`, tested against the same repository test suite as the in-memory one.
- Extend the lint rule so use cases can't import each other, and so `ports/` can only contain interfaces.
- Domain events (`TodoCompleted`) published through an outbound port, with a notification adapter.
- Optimistic concurrency with a version on each todo (see project 056) to replace the single-writer queue.
- A third delivery mechanism, such as a small web UI or a GraphQL resolver, to show that adding one doesn't change the inner layers.
- Users and authorisation, with ownership checks in the use cases and the authenticated user passed in as part of the input.
