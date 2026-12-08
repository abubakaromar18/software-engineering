using ApiVersioning.Readers;
using Microsoft.AspNetCore.Http;
using Xunit;

namespace ApiVersioning.Tests;

public class ResolverTests
{
    private static readonly ApiVersionResolver Resolver = new(
    [
        new UrlSegmentApiVersionReader(),
        new HeaderApiVersionReader("Api-Version"),
        new MediaTypeApiVersionReader("acme"),
    ]);

    private static ApiVersionResolution Resolve(string path = "/customers", string? header = null, string? accept = null)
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

        return Resolver.Resolve(context.Request);
    }

    [Fact]
    public void No_version_anywhere_is_unspecified()
    {
        Assert.IsType<ApiVersionResolution.Unspecified>(Resolve());
    }

    [Theory]
    [InlineData("/v1/customers", null, null, ApiVersionScheme.UrlSegment)]
    [InlineData("/customers", "1.0", null, ApiVersionScheme.Header)]
    [InlineData("/customers", null, "application/vnd.acme.v1+json", ApiVersionScheme.MediaType)]
    public void Each_scheme_resolves_on_its_own(string path, string? header, string? accept, ApiVersionScheme scheme)
    {
        var resolved = Assert.IsType<ApiVersionResolution.Resolved>(Resolve(path, header, accept));

        Assert.Equal(new ApiVersion(1), resolved.Version);
        Assert.Equal(scheme, Assert.Single(resolved.Sources).Scheme);
    }

    [Fact]
    public void Schemes_that_agree_are_fine_even_when_spelled_differently()
    {
        var resolved = Assert.IsType<ApiVersionResolution.Resolved>(Resolve("/v2/customers", "2.0", "application/json; v=2"));

        Assert.Equal(new ApiVersion(2), resolved.Version);
        Assert.Equal(3, resolved.Sources.Count);
    }

    [Fact]
    public void Schemes_that_disagree_are_ambiguous()
    {
        var ambiguous = Assert.IsType<ApiVersionResolution.Ambiguous>(Resolve("/v1/customers", "2.0"));

        Assert.Equal(new[] { "1 (UrlSegment)", "2.0 (Header)" }, ambiguous.Values);
    }

    [Fact]
    public void Conflicting_values_in_one_header_are_ambiguous()
    {
        Assert.IsType<ApiVersionResolution.Ambiguous>(Resolve(header: "1.0, 2.0"));
    }

    [Fact]
    public void A_malformed_value_is_invalid_and_names_its_scheme()
    {
        var invalid = Assert.IsType<ApiVersionResolution.Invalid>(Resolve(header: "latest"));

        Assert.Equal("latest", invalid.RawValue);
        Assert.Equal(ApiVersionScheme.Header, invalid.Scheme);
    }
}
