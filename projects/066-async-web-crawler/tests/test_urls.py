import pytest

from crawler.urls import host_key, normalize, origin_of, remove_dot_segments


@pytest.mark.parametrize(
    ("url", "expected"),
    [
        ("HTTP://Example.COM", "http://example.com/"),
        ("http://example.com:80/a", "http://example.com/a"),
        ("https://example.com:443/a", "https://example.com/a"),
        ("http://example.com:8080/a", "http://example.com:8080/a"),
        ("http://example.com/a/../b/./c", "http://example.com/b/c"),
        ("http://example.com/a/b/..", "http://example.com/a/"),
        ("http://example.com/page#section", "http://example.com/page"),
        ("http://user:pw@example.com/", "http://example.com/"),
        ("http://example.com/s?b=2&a=1", "http://example.com/s?b=2&a=1"),
        ("  http://example.com/x  ", "http://example.com/x"),
        ("http://[::1]:8000/", "http://[::1]:8000/"),
    ],
)
def test_normalize_canonical_forms(url: str, expected: str) -> None:
    assert normalize(url) == expected


@pytest.mark.parametrize(
    "url", ["", "mailto:a@b.c", "javascript:void(0)", "ftp://example.com/", "/relative", "http://host:notaport/"]
)
def test_normalize_rejects_uncrawlable(url: str) -> None:
    assert normalize(url) is None


def test_normalize_resolves_relative_links_against_base() -> None:
    base = "http://site.test/blog/post-1"
    assert normalize("post-2", base) == "http://site.test/blog/post-2"
    assert normalize("../about", base) == "http://site.test/about"
    assert normalize("/", base) == "http://site.test/"
    assert normalize("#top", base) == "http://site.test/blog/post-1"
    assert normalize("//other.test/x", base) == "http://other.test/x"


def test_equivalent_urls_share_one_key() -> None:
    variants = ["http://Site.test:80/about", "http://site.test/blog/../about#team", "/about"]
    assert {normalize(v, "http://site.test/") for v in variants} == {"http://site.test/about"}


def test_remove_dot_segments_does_not_climb_above_root() -> None:
    assert remove_dot_segments("/../../x") == "/x"
    assert remove_dot_segments("/..") == "/"


def test_origin_and_host_key() -> None:
    assert origin_of("http://127.0.0.1:8000/a?b") == "http://127.0.0.1:8000"
    assert host_key("http://127.0.0.1:8000/a") == "127.0.0.1:8000"
