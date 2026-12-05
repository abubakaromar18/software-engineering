"""HTTP layer for /v1/books.

Handlers translate between HTTP (headers, status codes, links) and the
service. They contain no business rules.
"""

from __future__ import annotations

from typing import Annotated, Any

from fastapi import APIRouter, Body, Depends, Header, Query, Request, Response, status

from .etag import if_none_match_satisfied
from .models import Book, BookFields, BookPage, Genre
from .problems import problem_responses
from .query import SORTABLE_FIELDS, BookFilter
from .service import BookService, Versioned

router = APIRouter(prefix="/v1/books", tags=["books"])

MERGE_PATCH_MEDIA_TYPE = "application/merge-patch+json"


def get_service(request: Request) -> BookService:
    return request.app.state.book_service


ServiceDep = Annotated[BookService, Depends(get_service)]
IfMatch = Annotated[
    str | None,
    Header(description="ETag from a previous GET. Required for writes (428 if missing)."),
]
IfNoneMatch = Annotated[
    str | None,
    Header(description="ETag of a cached copy; a match returns 304 Not Modified."),
]


def _with_validators(response: Response, versioned: Versioned) -> Book:
    response.headers["ETag"] = versioned.etag
    # Clients may cache but must revalidate (cheap thanks to If-None-Match).
    response.headers["Cache-Control"] = "private, no-cache"
    return versioned.book


def book_filter(
    author: Annotated[str | None, Query(description="Exact author, case-insensitive.")] = None,
    genre: Genre | None = None,
    year_min: Annotated[int | None, Query(description="Inclusive lower bound.")] = None,
    year_max: Annotated[int | None, Query(description="Inclusive upper bound.")] = None,
    tag: Annotated[
        list[str], Query(description="Repeatable; a book must carry every tag given.")
    ] = [],  # noqa: B006 - FastAPI copies Query defaults per request
    q: Annotated[
        str | None, Query(min_length=1, max_length=100, description="Substring of the title.")
    ] = None,
) -> BookFilter:
    return BookFilter(
        author=author, genre=genre, year_min=year_min, year_max=year_max, tags=tuple(tag), q=q
    )


@router.get(
    "",
    response_model=BookPage,
    summary="List books",
    responses={304: {"description": "Not Modified"}, **problem_responses(400, 422)},
)
def list_books(
    request: Request,
    response: Response,
    service: ServiceDep,
    if_none_match: IfNoneMatch = None,
    flt: BookFilter = Depends(book_filter),
    sort: Annotated[
        str | None,
        Query(
            description=f"Comma-separated fields from {', '.join(SORTABLE_FIELDS)}; "
            "prefix with '-' for descending. Default: created_at.",
            examples=["-year,title"],
        ),
    ] = None,
    limit: Annotated[int | None, Query(ge=1, description="Page size.")] = None,
    cursor: Annotated[
        str | None, Query(description="Opaque next_cursor from the previous page.")
    ] = None,
) -> Any:
    listing = service.list(flt, sort, limit, cursor)
    if if_none_match and if_none_match_satisfied(if_none_match, listing.etag):
        return Response(status_code=status.HTTP_304_NOT_MODIFIED, headers={"ETag": listing.etag})
    response.headers["ETag"] = listing.etag
    if listing.page.next_cursor:
        next_url = request.url.include_query_params(cursor=listing.page.next_cursor)
        response.headers["Link"] = f'<{next_url}>; rel="next"'
    return listing.page


@router.post(
    "",
    response_model=Book,
    status_code=status.HTTP_201_CREATED,
    summary="Create a book",
    responses=problem_responses(409, 422),
)
def create_book(
    request: Request, response: Response, service: ServiceDep, fields: BookFields
) -> Book:
    created = service.create(fields)
    response.headers["Location"] = str(request.url_for("get_book", book_id=created.book.id))
    return _with_validators(response, created)


@router.get(
    "/{book_id}",
    name="get_book",
    response_model=Book,
    summary="Fetch one book",
    responses={304: {"description": "Not Modified"}, **problem_responses(404)},
)
def get_book(
    book_id: str, response: Response, service: ServiceDep, if_none_match: IfNoneMatch = None
) -> Any:
    current = service.get(book_id)
    if if_none_match and if_none_match_satisfied(if_none_match, current.etag):
        return Response(status_code=status.HTTP_304_NOT_MODIFIED, headers={"ETag": current.etag})
    return _with_validators(response, current)


@router.put(
    "/{book_id}",
    response_model=Book,
    summary="Replace a book",
    responses=problem_responses(404, 409, 412, 422, 428),
)
def replace_book(
    book_id: str,
    fields: BookFields,
    response: Response,
    service: ServiceDep,
    if_match: IfMatch = None,
) -> Book:
    return _with_validators(response, service.replace(book_id, fields, if_match))


@router.patch(
    "/{book_id}",
    response_model=Book,
    summary="Partially update a book (JSON Merge Patch, RFC 7396)",
    responses=problem_responses(404, 409, 412, 422, 428),
)
def patch_book(
    book_id: str,
    response: Response,
    service: ServiceDep,
    patch: Annotated[
        dict[str, Any],
        Body(
            media_type=MERGE_PATCH_MEDIA_TYPE,
            description="Keys present overwrite; null removes an optional field.",
            examples=[{"tags": ["classic"], "isbn": None}],
        ),
    ],
    if_match: IfMatch = None,
) -> Book:
    return _with_validators(response, service.patch(book_id, patch, if_match))


@router.delete(
    "/{book_id}",
    status_code=status.HTTP_204_NO_CONTENT,
    summary="Delete a book",
    responses=problem_responses(404, 412, 428),
)
def delete_book(book_id: str, service: ServiceDep, if_match: IfMatch = None) -> Response:
    service.delete(book_id, if_match)
    return Response(status_code=status.HTTP_204_NO_CONTENT)

