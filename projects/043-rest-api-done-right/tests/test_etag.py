import pytest

from bookshelf.etag import compute_etag, if_match_satisfied, if_none_match_satisfied


def test_etag_is_stable_and_key_order_independent():
    assert compute_etag({"a": 1, "b": 2}) == compute_etag({"b": 2, "a": 1})


def test_etag_changes_with_content():
    assert compute_etag({"a": 1}) != compute_etag({"a": 2})


def test_weak_etag_has_prefix():
    tag = compute_etag({"a": 1}, weak=True)
    assert tag.startswith('W/"') and tag.endswith('"')


@pytest.mark.parametrize(
    "header, expected",
    [
        ('"abc"', True),
        ('"zzz", "abc"', True),
        ("*", True),
        ('W/"abc"', False),  # strong comparison: weak tags never match If-Match
        ('"zzz"', False),
        ("", False),
    ],
)
def test_if_match_uses_strong_comparison(header, expected):
    assert if_match_satisfied(header, '"abc"') is expected


@pytest.mark.parametrize(
    "header, expected",
    [('"abc"', True), ('W/"abc"', True), ('"x", W/"abc"', True), ("*", True), ('"x"', False)],
)
def test_if_none_match_uses_weak_comparison(header, expected):
    assert if_none_match_satisfied(header, 'W/"abc"') is expected


def test_rejects_malformed_current_tag():
    with pytest.raises(ValueError):
        if_match_satisfied('"a"', "not-quoted")
