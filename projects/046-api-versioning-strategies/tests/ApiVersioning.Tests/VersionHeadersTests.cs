using Xunit;

namespace ApiVersioning.Tests;

public class VersionHeadersTests
{
    private static readonly DateTimeOffset When = new(2026, 6, 1, 0, 0, 0, TimeSpan.Zero);

    [Fact]
    public void Deprecation_is_an_rfc9745_structured_date()
    {
        Assert.Equal("@1780272000", VersionHeaders.FormatDeprecation(When));
    }

    [Fact]
    public void Sunset_is_an_rfc8594_http_date_in_gmt()
    {
        Assert.Equal("Mon, 01 Jun 2026 00:00:00 GMT", VersionHeaders.FormatSunset(When));
        Assert.Equal("Mon, 01 Jun 2026 00:00:00 GMT", VersionHeaders.FormatSunset(When.ToOffset(TimeSpan.FromHours(-5))));
    }

    [Fact]
    public void Deprecation_link_uses_the_deprecation_relation()
    {
        Assert.Equal(
            "<https://docs.example.com/migrate>; rel=\"deprecation\"; type=\"text/html\"",
            VersionHeaders.FormatDeprecationLink(new Uri("https://docs.example.com/migrate")));
    }

    [Fact]
    public void Version_lists_are_comma_separated_canonical_versions()
    {
        Assert.Equal("1.0, 2.1", VersionHeaders.FormatList([new ApiVersion(1), new ApiVersion(2, 1)]));
    }
}
