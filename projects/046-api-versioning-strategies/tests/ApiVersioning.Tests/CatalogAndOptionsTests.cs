using ApiVersioning.Tests.Support;
using Microsoft.Extensions.Options;
using Xunit;

namespace ApiVersioning.Tests;

public class CatalogAndOptionsTests
{
    private static readonly DateTimeOffset Deprecated = new(2026, 6, 1, 0, 0, 0, TimeSpan.Zero);
    private static readonly DateTimeOffset Sunset = new(2027, 6, 30, 0, 0, 0, TimeSpan.Zero);

    private static ApiVersioningOptions ValidOptions()
    {
        var options = new ApiVersioningOptions { DefaultVersion = "2.0", MediaTypeVendor = "acme" };
        options.Versions.Add(new ApiVersionPolicyOptions { Version = "1.0", Deprecated = Deprecated, Sunset = Sunset });
        options.Versions.Add(new ApiVersionPolicyOptions { Version = "2.0" });
        return options;
    }

    private static (ApiVersionCatalog Catalog, ManualTimeProvider Clock) Catalog(DateTimeOffset now)
    {
        var clock = new ManualTimeProvider(now);
        return (new ApiVersionCatalog(Options.Create(ValidOptions()), clock), clock);
    }

    // ---- Catalog ----

    [Fact]
    public void Status_follows_the_clock_through_the_whole_lifecycle()
    {
        var (catalog, clock) = Catalog(Deprecated.AddDays(-1));
        var v1 = new ApiVersion(1);

        Assert.Equal(ApiVersionStatus.Supported, catalog.StatusOf(v1));

        clock.Now = Deprecated;
        Assert.Equal(ApiVersionStatus.Deprecated, catalog.StatusOf(v1));

        clock.Now = Sunset;
        Assert.Equal(ApiVersionStatus.Retired, catalog.StatusOf(v1));

        Assert.Equal(ApiVersionStatus.Supported, catalog.StatusOf(new ApiVersion(2)));
        Assert.Equal(ApiVersionStatus.Unknown, catalog.StatusOf(new ApiVersion(3)));
    }

    [Fact]
    public void Served_and_deprecated_lists_exclude_retired_versions()
    {
        var (catalog, clock) = Catalog(Deprecated.AddDays(1));

        Assert.Equal(new[] { new ApiVersion(1), new ApiVersion(2) }, catalog.ServedVersions());
        Assert.Equal(new[] { new ApiVersion(1) }, catalog.DeprecatedVersions());

        clock.Now = Sunset.AddDays(1);
        Assert.Equal(new[] { new ApiVersion(2) }, catalog.ServedVersions());
        Assert.Empty(catalog.DeprecatedVersions());
    }

    [Fact]
    public void Describe_lists_every_version_in_order_with_status()
    {
        var (catalog, _) = Catalog(Deprecated.AddDays(1));

        var described = catalog.Describe();

        Assert.Equal(new[] { "1.0", "2.0" }, described.Select(d => d.Version));
        Assert.Equal(new[] { ApiVersionStatus.Deprecated, ApiVersionStatus.Supported }, described.Select(d => d.Status));
    }

    // ---- Options validation ----

    private static ValidateOptionsResult Validate(ApiVersioningOptions options) =>
        new ApiVersioningOptionsValidator().Validate(null, options);

    [Fact]
    public void Valid_options_pass()
    {
        Assert.True(Validate(ValidOptions()).Succeeded);
    }

    [Fact]
    public void Default_version_must_be_configured()
    {
        var options = ValidOptions();
        options.DefaultVersion = "3.0";

        Assert.Contains("DefaultVersion 3.0 is not one of the configured Versions.", Validate(options).Failures!);
    }

    [Fact]
    public void Duplicate_versions_are_detected_by_value()
    {
        var options = ValidOptions();
        options.Versions.Add(new ApiVersionPolicyOptions { Version = "2" });

        Assert.Contains("Version 2.0 is listed more than once.", Validate(options).Failures!);
    }

    [Fact]
    public void Sunset_cannot_precede_deprecation()
    {
        var options = ValidOptions();
        options.Versions[0].Sunset = Deprecated.AddDays(-1);

        Assert.True(Validate(options).Failed);
        Assert.Contains("Sunset", Validate(options).FailureMessage!);
    }

    [Theory]
    [InlineData("")]
    [InlineData("a b")]
    public void Vendor_must_be_a_single_token(string vendor)
    {
        var options = ValidOptions();
        options.MediaTypeVendor = vendor;

        Assert.True(Validate(options).Failed);
    }

    [Fact]
    public void All_problems_are_reported_together()
    {
        var options = new ApiVersioningOptions { DefaultVersion = "x", HeaderName = "" };

        var failures = Validate(options).Failures!.ToList();

        Assert.Equal(3, failures.Count); // no versions, bad default, no header (vendor has a default)
    }
}
