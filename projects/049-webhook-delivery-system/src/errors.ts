/**
 * Application errors. Each carries the HTTP status the admin API should map
 * it to, so the transport layer never has to inspect error messages.
 */
export abstract class AppError extends Error {
  abstract readonly httpStatus: number;

  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class ValidationError extends AppError {
  readonly httpStatus = 400;
}

export class UnauthorizedError extends AppError {
  readonly httpStatus = 401;
}

export class NotFoundError extends AppError {
  readonly httpStatus = 404;
}

export class ConflictError extends AppError {
  readonly httpStatus = 409;
}

export class PayloadTooLargeError extends AppError {
  readonly httpStatus = 413;
}
