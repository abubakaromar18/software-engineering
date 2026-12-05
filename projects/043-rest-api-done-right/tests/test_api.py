"""End-to-end HTTP behaviour through FastAPI's TestClient."""

import json

import pytest
from fastapi.testclient import TestClient

from bookshelf.app import create_app
from bookshelf.config import Settings
from bookshelf.repository import InMemoryBookRepository

from conftest import MERGE_PATCH, book_payload

PROBLEM = "application/problem+json"


def assert_problem(response, status, slug):
    assert response.status_code == status, response.text
    assert response.headers["content-type"] == PROBLEM
    body = response.json()
    assert body["status"] == status
    assert body["type"].endswith("/problems/" + slug)
    assert body["title"]
    assert body["instance"] == response.request.url.path
    return body


def merge_patch(client, url, patch, etag=None):
    headers = {"content-type": MERGE_PATCH}
    if etag:
        headers["If-Match"] = etag
    return client.patch(url, content=json.dumps(patch), headers=headers)


# -- create / read -----------------------------------------------------------


def test_create_returns_201_location_and_etag(client):
    response = client.post("/v1/books", json=book_payload(tags=[" Craft ", "craft", "TDD"]))
    assert response.status_code == 201
    body = response.json()
    assert response.headers["location"].endswith(f"/v1/books/{body['id']}")
    assert response.headers["etag"].startswith('"')
    assert body["tags"] == ["craft", "tdd"]  # normalised
    assert client.get(response.headers["location"]).json() == body


def test_create_validation_errors_are_listed_per_field(client):
    response = client.post("/v1/books", json=book_payload(year=1000, genre="poetry", extra=1))
    body = assert_problem(response, 422, "validation-error")
    locations = {e["location"] for e in body["errors"]}
    assert locations == {"body.year", "body.genre", "body.extra"}


def test_duplicate_isbn_is_409(client, make_book):
    make_book(isbn="9780201485677")
    response = client.post("/v1/books", json=book_payload(title="Copy", isbn="9780201485677"))
    assert_problem(response, 409, "duplicate-isbn")


def test_unknown_book_is_404_problem(client):
    assert_problem(client.get("/v1/books/nope"), 404, "not-found")


def test_unknown_route_and_method_are_problems(client):
    assert_problem(client.get("/v1/nothing"), 404, "not-found")
    response = client.post("/v1/books/abc")
    assert_problem(response, 405, "method-not-allowed")
    assert "allow" in response.headers


def test_get_with_matching_if_none_match_is_304(client, make_book):
    book = make_book()
    url = f"/v1/books/{book['id']}"
    etag = client.get(url).headers["etag"]
    not_modified = client.get(url, headers={"If-None-Match": etag})
    assert not_modified.status_code == 304
    assert not_modified.content == b""
    assert not_modified.headers["etag"] == etag
    assert client.get(url, headers={"If-None-Match": '"stale"'}).status_code == 200


# -- conditional writes ------------------------------------------------------


def test_writes_without_if_match_are_428(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    assert_problem(client.put(url, json=book_payload()), 428, "precondition-required")
    assert_problem(merge_patch(client, url, {"year": 2000}), 428, "precondition-required")
    assert_problem(client.delete(url), 428, "precondition-required")


def test_put_replaces_and_returns_new_etag(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    response = client.put(url, json=book_payload(title="Refactoring, 2nd ed.", year=2018),
                          headers={"If-Match": etag})
    assert response.status_code == 200
    assert response.json()["title"] == "Refactoring, 2nd ed."
    assert response.headers["etag"] != etag


def test_lost_update_is_prevented(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    # Alice and Bob both read the same version; Alice writes first.
    assert merge_patch(client, url, {"year": 2001}, etag).status_code == 200
    bob = merge_patch(client, url, {"year": 2002}, etag)
    assert_problem(bob, 412, "precondition-failed")
    assert client.get(url).json()["year"] == 2001


def test_if_match_star_and_weak_tags(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    assert_problem(merge_patch(client, url, {"year": 2003}, f"W/{etag}"), 412, "precondition-failed")
    assert merge_patch(client, url, {"year": 2003}, "*").status_code == 200


def test_merge_patch_semantics(client, make_book):
    url = f"/v1/books/{make_book(isbn='9780201485677')['id']}"
    etag = client.get(url).headers["etag"]
    response = merge_patch(client, url, {"isbn": None, "tags": ["classic"]}, etag)
    assert response.status_code == 200
    body = response.json()
    assert body["isbn"] is None
    assert body["tags"] == ["classic"]
    assert body["title"] == "Refactoring"  # untouched


def test_merge_patch_cannot_remove_required_field_or_set_server_fields(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    body = assert_problem(merge_patch(client, url, {"title": None}, etag), 422, "validation-error")
    assert body["errors"][0]["location"] == "body.title"
    body = assert_problem(merge_patch(client, url, {"id": "hijack"}, etag), 422, "validation-error")
    assert body["errors"][0]["location"] == "body.id"


def test_merge_patch_body_must_be_an_object(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    assert_problem(merge_patch(client, url, ["not", "an", "object"], etag), 422, "validation-error")


def test_delete_then_gone(client, make_book):
    url = f"/v1/books/{make_book()['id']}"
    etag = client.get(url).headers["etag"]
    response = client.delete(url, headers={"If-Match": etag})
    assert response.status_code == 204
    assert response.content == b""
    assert_problem(client.get(url), 404, "not-found")


def test_if_match_can_be_disabled_by_configuration():
    client = TestClient(create_app(Settings(require_if_match=False), InMemoryBookRepository()))
    created = client.post("/v1/books", json=book_payload()).json()
    response = merge_patch(client, f"/v1/books/{created['id']}", {"year": 2005})
    assert response.status_code == 200


# -- collection --------------------------------------------------------------


def test_list_filters_and_sorts(client, make_book):
    make_book(title="Dune", author="Frank Herbert", year=1965, genre="fiction", tags=["sci-fi"])
    make_book(title="Dune Messiah", author="Frank Herbert", year=1969, genre="fiction",
              tags=["sci-fi"])
    make_book(title="Emma", author="Jane Austen", year=1815, genre="fiction", tags=["classic"])
    make_book()
    response = client.get(
        "/v1/books", params={"author": "frank herbert", "tag": "sci-fi", "sort": "-year"}
    )
    assert response.status_code == 200
    assert [b["title"] for b in response.json()["items"]] == ["Dune Messiah", "Dune"]
    response = client.get("/v1/books", params={"genre": "fiction", "year_max": 1900})
    assert [b["title"] for b in response.json()["items"]] == ["Emma"]


def test_link_header_walks_every_page(client, make_book):
    for i in range(12):
        make_book(title=f"Vol {i:02d}", year=2000 + i % 3)
    url, titles, pages = "/v1/books?sort=year,title&limit=5", [], 0
    while url:
        response = client.get(url)
        assert response.status_code == 200
        page = response.json()
        assert page["limit"] == 5
        titles += [b["title"] for b in page["items"]]
        pages += 1
        link = response.headers.get("link")
        assert (link is None) == (page["next_cursor"] is None)
        url = link[1 : link.index(">")] if link else None
    assert pages == 3
    assert len(titles) == len(set(titles)) == 12


def test_cursor_pagination_is_stable_under_inserts(client, make_book):
    for i in range(6):
        make_book(title=f"t{i}")
    first = client.get("/v1/books", params={"limit": 3}).json()
    make_book(title="inserted later")  # sorts last by created_at
    rest = client.get("/v1/books", params={"limit": 10, "cursor": first["next_cursor"]}).json()
    titles = [b["title"] for b in first["items"] + rest["items"]]
    assert titles == ["t0", "t1", "t2", "t3", "t4", "t5", "inserted later"]


def test_collection_etag_supports_304(client, make_book):
    make_book()
    etag = client.get("/v1/books").headers["etag"]
    assert etag.startswith('W/"')
    assert client.get("/v1/books", headers={"If-None-Match": etag}).status_code == 304
    make_book(title="Another")
    assert client.get("/v1/books", headers={"If-None-Match": etag}).status_code == 200


@pytest.mark.parametrize(
    "params, status, slug",
    [
        ({"sort": "price"}, 400, "invalid-query"),
        ({"year_min": 2000, "year_max": 1990}, 400, "invalid-query"),
        ({"limit": 51}, 400, "invalid-query"),
        ({"limit": 0}, 422, "validation-error"),
        ({"cursor": "garbage"}, 400, "invalid-query"),
        ({"genre": "poetry"}, 422, "validation-error"),
    ],
)
def test_bad_query_parameters(client, params, status, slug):
    assert_problem(client.get("/v1/books", params=params), status, slug)


def test_cursor_reused_with_other_filter_is_rejected(client, make_book):
    for i in range(3):
        make_book(title=f"x{i}")
    cursor = client.get("/v1/books", params={"limit": 1}).json()["next_cursor"]
    response = client.get("/v1/books", params={"limit": 1, "cursor": cursor, "q": "x"})
    body = assert_problem(response, 400, "invalid-query")
    assert "different filter" in body["detail"]


# -- docs & ops --------------------------------------------------------------


def test_openapi_documents_problem_responses(client):
    spec = client.get("/openapi.json").json()
    put = spec["paths"]["/v1/books/{book_id}"]["put"]
    for status in ("404", "409", "412", "422", "428"):
        content = put["responses"][status]["content"]
        assert list(content) == [PROBLEM]
        assert content[PROBLEM]["schema"]["$ref"].endswith("/Problem")
    patch = spec["paths"]["/v1/books/{book_id}"]["patch"]
    assert MERGE_PATCH in patch["requestBody"]["content"]
    assert client.get("/docs").status_code == 200


def test_unexpected_errors_become_500_problems_without_leaking(settings):
    class ExplodingRepository(InMemoryBookRepository):
        def all(self):
            raise RuntimeError("database password is hunter2")

    client = TestClient(create_app(settings, ExplodingRepository()), raise_server_exceptions=False)
    response = client.get("/v1/books")
    body = assert_problem(response, 500, "internal-error")
    assert "hunter2" not in response.text
    assert body["detail"] == "An unexpected error occurred."


def test_healthz(client):
    assert client.get("/healthz").json() == {"status": "ok"}


def test_seeded_app_lists_demo_books():
    client = TestClient(create_app(Settings(seed_demo_data=True), InMemoryBookRepository()))
    assert len(client.get("/v1/books").json()["items"]) == 7
