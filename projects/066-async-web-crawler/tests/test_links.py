from crawler.links import extract_links

PAGE = "http://site.test/blog/index.html"


def test_extracts_and_normalizes_links_in_document_order() -> None:
    html = """
    <a href="post-1">One</a>
    <a href="/about">About</a>
    <a href="post-1#comments">One again</a>
    <AREA HREF="map.html">
    <a href="mailto:x@y.z">mail</a>
    <a>no href</a>
    """
    result = extract_links(html, PAGE)
    assert result.links == (
        "http://site.test/blog/post-1",
        "http://site.test/about",
        "http://site.test/blog/map.html",
    )
    assert not result.nofollow


def test_rel_nofollow_links_are_skipped() -> None:
    html = '<a href="/a" rel="nofollow">a</a><a href="/b" rel="external NOFOLLOW">b</a><a href="/c">c</a>'
    assert extract_links(html, PAGE).links == ("http://site.test/c",)


def test_meta_robots_nofollow_drops_all_links() -> None:
    html = '<head><meta name="Robots" content="noindex, nofollow"></head><a href="/a">a</a>'
    result = extract_links(html, PAGE)
    assert result.links == ()
    assert result.nofollow and result.noindex


def test_meta_robots_none_means_noindex_and_nofollow() -> None:
    result = extract_links('<meta name="robots" content="none"><a href="/a">a</a>', PAGE)
    assert result.nofollow and result.noindex and result.links == ()


def test_base_href_changes_resolution_and_only_first_counts() -> None:
    html = '<base href="http://cdn.test/docs/"><base href="http://ignored.test/"><a href="intro">i</a>'
    assert extract_links(html, PAGE).links == ("http://cdn.test/docs/intro",)


def test_tolerates_malformed_html_and_entities() -> None:
    html = '<p><a href="/q?a=1&amp;b=2">x<div><a href=/unquoted>y'
    assert extract_links(html, PAGE).links == ("http://site.test/q?a=1&b=2", "http://site.test/unquoted")
