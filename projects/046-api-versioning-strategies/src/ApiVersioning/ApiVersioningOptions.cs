using Microsoft.Extensions.Options;

namespace ApiVersioning;

/// <summary>Bound from the <c>ApiVersioning</c> configuration section.</summary>
public sealed class ApiVersioningOptions
{
    public const string SectionName = "ApiVersioning";

    /// <summary>Version used when a request names none (if <see cref="AssumeDefaultVersionWhenUnspecified"/>).</summary>
    public string DefaultVersion { get; set; } = "1.0";

    /// <summary>
    /// <c>true</c> keeps old, version-unaware clients working; <c>false</c> forces every client to
    /// be explicit, which makes later default changes impossible to trip over.
    /// </summary>
    public bool AssumeDefaultVersionWhenUnspecified { get; set; } = true;

    public string HeaderName { get; set; } = "Api-Version";

    /// <summary>The <c>acme</c> in <c>application/vnd.acme.v2+json</c>.</summary>
    public string MediaTypeVendor { get; set; } = "example";

    /// <summary>Every version the API has ever shipped, with its lifecycle dates.</summary>
    public IList<ApiVersionPolicyOptions> Versions { get; } = [];
}

/// <summary>Lifecycle of one version. Dates are absolute instants so every replica agrees.</summary>
public sealed class ApiVersionPolicyOptions
{
    public string Version { get; set; } = string.Empty;

    /// <summary>When the version was (or will be) deprecated. Announced via the <c>Deprecation</c> header.</summary>
    public DateTimeOffset? Deprecated { get; set; }

    /// <summary>When the version stops being served. Announced via <c>Sunset</c>; afterwards 410 Gone.</summary>
    public DateTimeOffset? Sunset { get; set; }

    /// <summary>Migration guide, sent as <c>Link: &lt;...&gt;; rel="deprecation"</c>.</summary>
    public Uri? Documentation { get; set; }
}

/// <summary>
/// Fails fast at startup (via <c>ValidateOnStart</c>) on configuration that would otherwise
/// surface as confusing runtime behaviour, such as a default version that does not exist.
/// </summary>
public sealed class ApiVersioningOptionsValidator : IValidateOptions<ApiVersioningOptions>
{
    public ValidateOptionsResult Validate(string? name, ApiVersioningOptions options)
    {
        ArgumentNullException.ThrowIfNull(options);
        var errors = new List<string>();

        if (options.Versions.Count == 0)
        {
            errors.Add("At least one entry in ApiVersioning:Versions is required.");
        }

        var seen = new HashSet<ApiVersion>();
        foreach (var policy in options.Versions)
        {
            if (!ApiVersion.TryParse(policy.Version, out var version))
            {
                errors.Add($"'{policy.Version}' is not a valid version.");
                continue;
            }

            if (!seen.Add(version))
            {
                errors.Add($"Version {version} is listed more than once.");
            }

            if (policy is { Deprecated: { } deprecated, Sunset: { } sunset } && sunset < deprecated)
            {
                errors.Add($"Version {version}: Sunset ({sunset:O}) is before Deprecated ({deprecated:O}).");
            }
        }

        if (!ApiVersion.TryParse(options.DefaultVersion, out var defaultVersion))
        {
            errors.Add($"DefaultVersion '{options.DefaultVersion}' is not a valid version.");
        }
        else if (options.Versions.Count > 0 && !seen.Contains(defaultVersion))
        {
            errors.Add($"DefaultVersion {defaultVersion} is not one of the configured Versions.");
        }

        if (string.IsNullOrWhiteSpace(options.HeaderName))
        {
            errors.Add("HeaderName is required.");
        }

        if (string.IsNullOrWhiteSpace(options.MediaTypeVendor) || options.MediaTypeVendor.Any(char.IsWhiteSpace))
        {
            errors.Add("MediaTypeVendor is required and must not contain whitespace.");
        }

        return errors.Count == 0 ? ValidateOptionsResult.Success : ValidateOptionsResult.Fail(errors);
    }
}
