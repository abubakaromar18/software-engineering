/**
 * Errors raised when an enterprise business rule is violated.
 *
 * They live in the innermost layer so every outer layer can recognise them,
 * but they carry no transport concerns (no HTTP status codes, no exit codes):
 * deciding how a broken rule is reported is the job of an outer layer.
 */
export class DomainError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

/** A value failed validation, e.g. an empty title. */
export class ValidationError extends DomainError {}

/** A state change is not allowed from the entity's current state. */
export class InvalidTransitionError extends DomainError {}
