package dev.omar.payments.web;

import dev.omar.payments.idempotency.InvalidIdempotencyKeyException;
import java.net.URI;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.ProblemDetail;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;
import org.springframework.web.servlet.mvc.method.annotation.ResponseEntityExceptionHandler;

/**
 * Maps errors to RFC 9457 {@code application/problem+json}. Framework errors (missing header,
 * invalid body) are handled by the {@link ResponseEntityExceptionHandler} base class.
 */
@RestControllerAdvice
class ApiExceptionHandler extends ResponseEntityExceptionHandler {

    @ExceptionHandler(InvalidIdempotencyKeyException.class)
    ProblemDetail invalidKey(InvalidIdempotencyKeyException e) {
        return problem(HttpStatus.BAD_REQUEST, "invalid-idempotency-key", "Invalid Idempotency-Key", e.getMessage());
    }

    @ExceptionHandler(IdempotencyConflictException.InProgress.class)
    ResponseEntity<ProblemDetail> inProgress(IdempotencyConflictException.InProgress e) {
        ProblemDetail body = problem(HttpStatus.CONFLICT, "request-in-progress", "Request in progress", e.getMessage());
        return ResponseEntity.status(HttpStatus.CONFLICT)
                .header(HttpHeaders.RETRY_AFTER, Long.toString(e.retryAfter().toSeconds()))
                .body(body);
    }

    @ExceptionHandler(IdempotencyConflictException.KeyReused.class)
    ProblemDetail keyReused(IdempotencyConflictException.KeyReused e) {
        return problem(HttpStatus.UNPROCESSABLE_ENTITY, "idempotency-key-reused", "Idempotency-Key reused", e.getMessage());
    }

    @ExceptionHandler(PaymentNotFoundException.class)
    ProblemDetail notFound(PaymentNotFoundException e) {
        return problem(HttpStatus.NOT_FOUND, "payment-not-found", "Payment not found", e.getMessage());
    }

    private static ProblemDetail problem(HttpStatus status, String slug, String title, String detail) {
        ProblemDetail problem = ProblemDetail.forStatusAndDetail(status, detail);
        problem.setType(URI.create("urn:problem:" + slug));
        problem.setTitle(title);
        return problem;
    }
}
