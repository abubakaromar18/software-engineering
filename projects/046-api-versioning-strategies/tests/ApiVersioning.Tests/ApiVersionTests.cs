using Xunit;

namespace ApiVersioning.Tests;

public class ApiVersionTests
{
    [Theory]
    [InlineData("2", 2, 0)]
    [InlineData("2.1", 2, 1)]
    [InlineData(" 3.0 ", 3, 0)]
    [InlineData("10.12", 10, 12)]
    [InlineData("0.9", 0, 9)]
    public void TryParse_accepts_major_and_optional_minor(string text, int major, int minor)
    {
        Assert.True(ApiVersion.TryParse(text, out var version));
        Assert.Equal(new ApiVersion(major, minor), version);
    }

    [Theory]
    [InlineData("")]
    [InlineData("   ")]
    [InlineData("v2")]
    [InlineData("2.")]
    [InlineData(".1")]
    [InlineData("-1")]
    [InlineData("+2")]
    [InlineData("2.0.1")]
    [InlineData("2 .0")]
    [InlineData("two")]
    [InlineData("12345")]
    public void TryParse_rejects_malformed_input(string text)
    {
        Assert.False(ApiVersion.TryParse(text, out _));
    }

    [Fact]
    public void TryParse_rejects_null()
    {
        Assert.False(ApiVersion.TryParse(null, out _));
    }

    [Fact]
    public void Parse_throws_a_helpful_FormatException()
    {
        var ex = Assert.Throws<FormatException>(() => ApiVersion.Parse("latest"));
        Assert.Contains("'latest'", ex.Message);
    }

    [Fact]
    public void Short_and_long_forms_are_the_same_version()
    {
        Assert.Equal(ApiVersion.Parse("2"), ApiVersion.Parse("2.0"));
    }

    [Fact]
    public void Versions_sort_numerically_not_lexically()
    {
        var sorted = new[] { "10.0", "2.0", "9.1", "9.0", "1.10", "1.9" }.Select(ApiVersion.Parse).Order().Select(v => v.ToString());

        Assert.Equal(new[] { "1.9", "1.10", "2.0", "9.0", "9.1", "10.0" }, sorted);
        Assert.True(new ApiVersion(10) > new ApiVersion(9, 9));
        Assert.True(new ApiVersion(1, 0) <= new ApiVersion(1, 0));
    }

    [Theory]
    [InlineData(2, 0, "2.0", "2")]
    [InlineData(2, 1, "2.1", "2.1")]
    public void Renders_canonical_and_compact_forms(int major, int minor, string canonical, string compact)
    {
        var version = new ApiVersion(major, minor);
        Assert.Equal(canonical, version.ToString());
        Assert.Equal(compact, version.ToCompactString());
    }

    [Fact]
    public void Negative_components_are_rejected()
    {
        Assert.Throws<ArgumentOutOfRangeException>(() => new ApiVersion(-1));
        Assert.Throws<ArgumentOutOfRangeException>(() => new ApiVersion(1, -1));
    }
}
