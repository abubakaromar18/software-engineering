import pytest

from bookshelf.exceptions import InvalidQuery
from bookshelf.models import BookFields, Genre
from bookshelf.query import BookFilter, SortKey, encode_cursor, paginate, parse_sort


def add(repository, title, year, genre="fiction", author="A", tags=()):
    return repository.add(
        BookFields(title=title, author=author, year=year, genre=genre, tags=list(tags))
    )


def test_parse_sort_defaults_and_directions():
    assert parse_sort(None) == (SortKey("created_at"),)
    assert parse_sort("-year, title") == (SortKey("year", True), SortKey("title"))


@pytest.mark.parametrize("raw", ["price", "year,-year", "title,,year"])
def test_parse_sort_rejects_bad_specs(raw):
    with pytest.raises(InvalidQuery):
        parse_sort(raw)


def test_filter_rejects_inverted_year_range():
    with pytest.raises(InvalidQuery):
        BookFilter(year_min=2000, year_max=1990)


def test_filter_criteria_are_conjunctive(repository):
    a = add(repository, "Dune", 1965, tags=["sci-fi", "classic"])
    add(repository, "Dune Messiah", 1969, tags=["sci-fi"])
    add(repository, "Emma", 1815, genre="fiction", tags=["classic"])
    flt = BookFilter(q="dune", tags=("CLASSIC",), genre=Genre.FICTION)
    assert [r.id for r in repository.all() if flt.matches(r)] == [a.id]


def test_mixed_direction_sort_and_id_tiebreak(repository):
    add(repository, "b", 2000)
    add(repository, "a", 2000)
    add(repository, "c", 1990)
    page = paginate(repository.all(), BookFilter(), parse_sort("-year,title"), limit=10)
    assert [r.fields.title for r in page.items] == ["a", "b", "c"]
    assert page.next_cursor is None


def test_pages_cover_everything_exactly_once(repository):
    for i in range(13):
        add(repository, f"book {i:02d}", 1990 + i % 4)
    sort = parse_sort("year,-title")
    seen, cursor = [], None
    while True:
        page = paginate(repository.all(), BookFilter(), sort, limit=4, cursor=cursor)
        seen.extend(r.id for r in page.items)
        cursor = page.next_cursor
        if cursor is None:
            break
    assert len(seen) == len(set(seen)) == 13


def test_cursor_bound_to_filter_and_sort(repository):
    for i in range(3):
        add(repository, f"t{i}", 2000)
    page = paginate(repository.all(), BookFilter(), parse_sort("title"), limit=1)
    with pytest.raises(InvalidQuery, match="different filter or sort"):
        paginate(repository.all(), BookFilter(), parse_sort("-title"), limit=1, cursor=page.next_cursor)
    with pytest.raises(InvalidQuery, match="different filter"):
        paginate(
            repository.all(), BookFilter(year_min=1), parse_sort("title"), limit=1,
            cursor=page.next_cursor,
        )


@pytest.mark.parametrize("cursor", ["!!!", "bm90IGpzb24", encode_cursor([1], "wrong")])
def test_malformed_cursors_rejected(repository, cursor):
    with pytest.raises(InvalidQuery):
        paginate(repository.all(), BookFilter(), parse_sort(None), limit=1, cursor=cursor)
