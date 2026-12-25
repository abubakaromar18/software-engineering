/**
 * Error types. Every failure the user can cause is an AdrError, so the CLI can
 * print a clean one-line message for those and a stack trace only for real bugs.
 */

export class AdrError extends Error {
  constructor(message) {
    super(message);
    this.name = new.target.name;
  }
}

/** The command line itself is wrong (unknown command, missing argument). Exit code 2. */
export class UsageError extends AdrError {}

/** A record file exists but cannot be parsed. */
export class RecordFormatError extends AdrError {}

/** A record number was referenced that does not exist. */
export class NotFoundError extends AdrError {}

/** The request is well-formed but breaks a rule (e.g. superseding a record twice). */
export class InvariantError extends AdrError {}

/** The configuration file is invalid. */
export class ConfigError extends AdrError {}
