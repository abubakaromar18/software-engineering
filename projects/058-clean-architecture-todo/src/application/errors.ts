/**
 * Application-level failures: things that go wrong while orchestrating a use
 * case rather than inside an entity's rules.
 */
export class ApplicationError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class TodoNotFoundError extends ApplicationError {
  constructor(readonly todoId: string) {
    super(`Todo ${todoId} was not found`);
  }
}
