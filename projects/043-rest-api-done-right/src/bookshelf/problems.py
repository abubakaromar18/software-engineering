"""RFC 9457 problem+json error rendering.

Every error the API emits — domain errors, request validation, unknown
routes, unexpected crashes — leaves through this module, so clients can rely
on one machine-readable error shape.
"""

from __future__ import annotations

import logging
from dataclasses import dataclass
from http import HTTPStatus
from typing import Any

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import ValidationError
from starlette.exceptions import HTTPException as StarletteHTTPException

from .exceptions import (
    BookNotFound,
    BookshelfError,
    DuplicateIsbn,
    InvalidQuery,
    PreconditionFailed,
    PreconditionRequired,
    VersionConflict,
)
from .models import Problem

PROBLEM_MEDIA_TYPE = "application/problem+json"
logger = logging.getLogger(__name__)


@dataclass(frozen=True)
class ProblemType:
    status: int
    slug: str
    title: str


# The single table mapping application errors onto HTTP semantics.
_PROBLEM_TYPES: dict[type[BookshelfError], ProblemType] = {
    BookNotFound: ProblemType(404, "not-found", "Resource not found"),
    DuplicateIsbn: ProblemType(409, "duplicate-isbn", "ISBN already in use"),
    PreconditionFailed: ProblemType(412, "precondition-failed", "Precondition failed"),
    # Losing a compare-and-swap race means the client's view is stale: same remedy as 412.
    VersionConflict: ProblemType(412, "precondition-failed", "Precondition failed"),
    PreconditionRequired: ProblemType(428, "precondition-required", "Precondition required"),
    InvalidQuery: ProblemType(400, "invalid-query", "Invalid query parameters"),
}
_VALIDATION = ProblemType(422, "validation-error", "Request validation failed")
_INTERNAL = ProblemType(500, "internal-error", "Internal server error")


def problem_response(
    request: Request,
    problem_type: ProblemType,
    detail: str | None,
    base_uri: str,
    *,
    headers: dict[str, str] | None = None,
    **extensions: Any,
) -> JSONResponse:
    body: dict[str, Any] = {
        "type": base_uri + problem_type.slug,
        "title": problem_type.title,
        "status": problem_type.status,
        "detail": detail,
        "instance": request.url.path,
        **extensions,
    }
    return JSONResponse(
        {k: v for k, v in body.items() if v is not None},
        status_code=problem_type.status,
        media_type=PROBLEM_MEDIA_TYPE,
        headers=headers,
    )


def _field_errors(errors: list[dict[str, Any]], prefix: tuple[str, ...] = ()) -> list[dict[str, str]]:
    return [
        {
            "location": ".".join(str(part) for part in (*prefix, *err["loc"])),
            "message": err["msg"],
        }
        for err in errors
    ]


def install_problem_handlers(app: FastAPI, base_uri: str) -> None:
    """Register exception handlers that render every error as problem+json."""

    @app.exception_handler(BookshelfError)
    async def _domain(request: Request, exc: BookshelfError) -> JSONResponse:
        problem_type = next(
            pt for cls, pt in _PROBLEM_TYPES.items() if isinstance(exc, cls)
        )
        return problem_response(request, problem_type, exc.detail, base_uri)

    @app.exception_handler(RequestValidationError)
    async def _request_validation(request: Request, exc: RequestValidationError) -> JSONResponse:
        return problem_response(
            request,
            _VALIDATION,
            "One or more fields are invalid.",
            base_uri,
            errors=_field_errors(list(exc.errors())),
        )

    @app.exception_handler(ValidationError)
    async def _model_validation(request: Request, exc: ValidationError) -> JSONResponse:
        # Raised by the service when a merge patch yields an invalid document.
        return problem_response(
            request,
            _VALIDATION,
            "The patched document is invalid.",
            base_uri,
            errors=_field_errors(list(exc.errors()), prefix=("body",)),
        )

    @app.exception_handler(StarletteHTTPException)
    async def _http(request: Request, exc: StarletteHTTPException) -> JSONResponse:
        # Framework-raised errors (unknown route, wrong method, bad media type).
        phrase = HTTPStatus(exc.status_code).phrase
        problem_type = ProblemType(exc.status_code, phrase.lower().replace(" ", "-"), phrase)
        detail = exc.detail if isinstance(exc.detail, str) and exc.detail != phrase else None
        return problem_response(request, problem_type, detail, base_uri, headers=exc.headers)

    @app.exception_handler(Exception)
    async def _unhandled(request: Request, exc: Exception) -> JSONResponse:
        # Log the details server-side; never leak stack traces to clients.
        logger.exception("Unhandled error on %s %s", request.method, request.url.path)
        return problem_response(request, _INTERNAL, "An unexpected error occurred.", base_uri)


def problem_responses(*statuses: int) -> dict[int | str, dict[str, Any]]:
    """OpenAPI ``responses`` entries documenting problem+json bodies.

    FastAPI attaches ``model`` schemas to application/json; see
    ``use_problem_media_type`` for the fix-up that moves them.
    """
    return {
        status: {"description": HTTPStatus(status).phrase, "model": Problem}
        for status in statuses
    }


def use_problem_media_type(spec: dict[str, Any]) -> dict[str, Any]:
    """Re-label documented error bodies as application/problem+json in an OpenAPI spec."""
    for path_item in spec.get("paths", {}).values():
        for operation in path_item.values():
            for code, response in operation.get("responses", {}).items():
                content = response.get("content", {})
                if code.isdigit() and int(code) >= 400 and "application/json" in content:
                    content[PROBLEM_MEDIA_TYPE] = content.pop("application/json")
    return spec
