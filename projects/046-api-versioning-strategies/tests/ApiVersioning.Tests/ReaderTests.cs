using ApiVersioning.Readers;
using Microsoft.AspNetCore.Http;
using Xunit;

namespace ApiVersioning.Tests;

public class ReaderTests
{
    private static HttpRequest Request(string path = "/customers", string? header = null, string? accept = null)
    {
        var context = new DefaultHttpContext();
        context.Request.Path = path;
        if (header is not null)
        {
            context.Request.Headers["Api-Version"] = header;
        }

        if (accept is not null)
        {
            context.Request.Headers.Accept = accept;
        }

        return context.Request;
    }

    // ---- URL segment ----

    [Theory]
    [InlineData("/v2/customers", "2")]
    [InlineData("/v1.0/customers/42", "1.0")]
    [InlineData("/V3", "3")]
    public void Url_reader_reads_a_leading_version_segment(string path, string expected)
    {
        Assert.Equal(new[] { expected }, new UrlSegmentApiVersionReader().Read(Request(path)));
    }

    [Theory]
    [InlineData("/customers")]
    [InlineData("/videos/1")]
    [InlineData("/v2beta/customers")]
    [InlineData("/customers/v2")]
    [InlineData("/v/customers")]
    public void Url_reader_ignores_paths_that_merely_resemble_a_version(string path)
    {
        Assert.Empty(new UrlSegmentApiVersionReader().Read(Request(path)));
    }

    [Theory]
    [InlineData("/v2/customers/5", "/v2", "/customers/5")]
    [InlineData("/v2", "/v2", "/")]
    [InlineData("/v1.0/", "/v1.0", "/")]
    public void Url_reader_moves_the_prefix_into_PathBase(string path, string expectedBase, string expectedPath)
    {
        var request = Request(path);

        new UrlSegmentApiVersionReader().OnVersionSelected(request.HttpContext, new ApiVersion(2));

        Assert.Equal(expectedBase, request.PathBase.Value);
        Assert.Equal(expectedPath, request.Path.Value);
    }

    // ---- Header ----

    [Fact]
    public void Header_reader_reads_the_configured_header()
    {
        Assert.Equal(new[] { "2.0" }, new HeaderApiVersionReader("Api-Version").Read(Request(header: "2.0")));
        Assert.Empty(new HeaderApiVersionReader("X-Version").Read(Request(header: "2.0")));
    }

    [Fact]
    public void Header_reader_returns_every_value_so_conflicts_are_visible()
    {
        Assert.Equal(new[] { "1.0", "2.0" }, new HeaderApiVersionReader("Api-Version").Read(Request(header: "1.0, 2.0")));
    }

    [Fact]
    public void Header_reader_returns_nothing_when_absent()
    {
        Assert.Empty(new HeaderApiVersionReader("Api-Version").Read(Request()));
    }

    // ---- Media type ----

    [Theory]
    [InlineData("application/vnd.acme.v2+json", "2")]
    [InlineData("application/vnd.acme.v1.0+json", "1.0")]
    [InlineData("APPLICATION/VND.ACME.V2+JSON", "2")]
    [InlineData("application/json; v=1.0", "1.0")]
    [InlineData("application/json;v=2", "2")]
    public void Media_type_reader_reads_vendor_types_and_the_version_parameter(string accept, string expected)
    {
        Assert.Equal(new[] { expected }, new MediaTypeApiVersionReader("acme").Read(Request(accept: accept)));
    }

    [Theory]
    [InlineData("application/json")]
    [InlineData("*/*")]
    [InlineData("application/vnd.other.v2+json")]
    public void Media_type_reader_ignores_unversioned_or_foreign_types(string accept)
    {
        Assert.Empty(new MediaTypeApiVersionReader("acme").Read(Request(accept: accept)));
    }

    [Fact]
    public void Media_type_reader_picks_the_highest_quality_versioned_entry()
    {
        var reader = new MediaTypeApiVersionReader("acme");

        var read = reader.Read(Request(accept: "application/vnd.acme.v1+json;q=0.5, application/vnd.acme.v2+json, */*;q=0.1"));

        Assert.Equal(new[] { "2" }, read);
    }

    [Fact]
    public void Media_type_reader_treats_q_zero_as_not_acceptable()
    {
        var read = new MediaTypeApiVersionReader("acme").Read(Request(accept: "application/vnd.acme.v1+json;q=0, application/json; v=2"));

        Assert.Equal(new[] { "2" }, read);
    }

    [Fact]
    public void Media_type_reader_formats_the_vendor_type_compactly()
    {
        var reader = new MediaTypeApiVersionReader("acme");
        Assert.Equal("application/vnd.acme.v2+json", reader.FormatVendorMediaType(new ApiVersion(2)));
        Assert.Equal("application/vnd.acme.v2.1+json", reader.FormatVendorMediaType(new ApiVersion(2, 1)));
    }
}
