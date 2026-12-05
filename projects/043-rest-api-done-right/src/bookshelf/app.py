"""Application factory and entry point (composition root).

All wiring happens here: settings, repository, service, error handlers and
routes. Tests call ``create_app`` with their own settings and repository
instead of patching globals.
"""

from __future__ import annotations

from fastapi import FastAPI
from fastapi.openapi.utils import get_openapi

from . import __version__
from .config import Settings
from .problems import install_problem_handlers, use_problem_media_type
from .repository import BookRepository, InMemoryBookRepository
from .routes import router
from .seed import seed
from .service import BookService

DESCRIPTION = """
A small bookshelf API that demonstrates HTTP API design details:

* **Cursor pagination** with opaque `next_cursor` and RFC 8288 `Link` headers.
* **Filtering and sorting** (`?genre=fiction&sort=-year,title`).
* **ETags and conditional requests**: `If-None-Match` -> 304, `If-Match` -> 412/428.
* **JSON Merge Patch** (RFC 7396) for partial updates.
* **Problem Details** (RFC 9457) for every error, as `application/problem+json`.
"""


def create_app(
    settings: Settings | None = None, repository: BookRepository | None = None
) -> FastAPI:
    settings = settings or Settings.from_env()
    repository = repository if repository is not None else InMemoryBookRepository()
    if settings.seed_demo_data:
        seed(repository)

    app = FastAPI(
        title="Bookshelf API",
        version=__version__,
        description=DESCRIPTION,
        openapi_tags=[{"name": "books", "description": "The book collection resource."}],
    )
    app.state.settings = settings
    app.state.book_service = BookService(repository, settings)
    install_problem_handlers(app, settings.problem_base_uri)
    app.include_router(router)

    def openapi() -> dict:
        if app.openapi_schema is None:
            app.openapi_schema = use_problem_media_type(get_openapi_spec(app))
        return app.openapi_schema

    app.openapi = openapi  # type: ignore[method-assign]

    @app.get("/healthz", tags=["ops"], summary="Liveness probe")
    def healthz() -> dict[str, str]:
        return {"status": "ok"}

    return app


def get_openapi_spec(app: FastAPI) -> dict:
    return get_openapi(
        title=app.title,
        version=app.version,
        description=app.description,
        routes=app.routes,
        tags=app.openapi_tags,
    )


def main() -> None:  # pragma: no cover - thin launcher
    import uvicorn

    settings = Settings.from_env()
    uvicorn.run(create_app(settings), host=settings.host, port=settings.port)


if __name__ == "__main__":  # pragma: no cover
    main()
