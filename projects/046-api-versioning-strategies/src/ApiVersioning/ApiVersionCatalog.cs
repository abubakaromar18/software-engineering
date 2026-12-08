using Microsoft.Extensions.Options;

namespace ApiVersioning;

/// <summary>Where a version is in its lifecycle at a given instant.</summary>
public enum ApiVersionStatus
{
    /// <summary>Never shipped.</summary>
    Unknown,

    /// <summary>Served, no deprecation in effect.</summary>
    Supported,

    /// <summary>Still served, but clients should migrate.</summary>
    Deprecated,

    /// <summary>Past its sunset; no longer served.</summary>
    Retired,
}

/// <summary>A version's parsed, validated lifecycle.</summary>
public sealed record ApiVersionPolicy(ApiVersion Version, DateTimeOffset? Deprecated, DateTimeOffset? Sunset, Uri? Documentation);

/// <summary>The lifecycle of one version as seen at a particular instant (for discovery endpoints).</summary>
public sealed record ApiVersionDescription(string Version, ApiVersionStatus Status, DateTimeOffset? Deprecated, DateTimeOffset? Sunset, Uri? Documentation);

/// <summary>
/// The single source of truth for which versions exist and their state <i>now</i>. Status is
/// computed from dates on every call (through an injected <see cref="TimeProvider"/>) rather than
/// stored, so a version deprecates and retires on schedule without a redeploy, and tests can move
/// the clock instead of editing config.
/// </summary>
public sealed class ApiVersionCatalog
{
    private readonly TimeProvider _time;
    private readonly Dictionary<ApiVersion, ApiVersionPolicy> _policies;

    public ApiVersionCatalog(IOptions<ApiVersioningOptions> options, TimeProvider time)
    {
        ArgumentNullException.ThrowIfNull(options);
        var value = options.Value; // already validated by ApiVersioningOptionsValidator
        _time = time;
        DefaultVersion = ApiVersion.Parse(value.DefaultVersion);
        AssumeDefaultVersionWhenUnspecified = value.AssumeDefaultVersionWhenUnspecified;
        _policies = value.Versions
            .Select(v => new ApiVersionPolicy(ApiVersion.Parse(v.Version), v.Deprecated, v.Sunset, v.Documentation))
            .ToDictionary(p => p.Version);
    }

    public ApiVersion DefaultVersion { get; }

    public bool AssumeDefaultVersionWhenUnspecified { get; }

    public ApiVersionPolicy? Find(ApiVersion version) => _policies.GetValueOrDefault(version);

    public ApiVersionStatus StatusOf(ApiVersion version) =>
        _policies.TryGetValue(version, out var policy) ? StatusOf(policy, _time.GetUtcNow()) : ApiVersionStatus.Unknown;

    /// <summary>Versions a client may call right now (supported or deprecated), ascending.</summary>
    public IReadOnlyList<ApiVersion> ServedVersions() => VersionsWhere(s => s is ApiVersionStatus.Supported or ApiVersionStatus.Deprecated);

    /// <summary>Served versions that are deprecated, ascending.</summary>
    public IReadOnlyList<ApiVersion> DeprecatedVersions() => VersionsWhere(s => s is ApiVersionStatus.Deprecated);

    public IReadOnlyList<ApiVersionDescription> Describe()
    {
        var now = _time.GetUtcNow();
        return _policies.Values
            .OrderBy(p => p.Version)
            .Select(p => new ApiVersionDescription(p.Version.ToString(), StatusOf(p, now), p.Deprecated, p.Sunset, p.Documentation))
            .ToList();
    }

    private static ApiVersionStatus StatusOf(ApiVersionPolicy policy, DateTimeOffset now) => policy switch
    {
        { Sunset: { } sunset } when now >= sunset => ApiVersionStatus.Retired,
        { Deprecated: { } deprecated } when now >= deprecated => ApiVersionStatus.Deprecated,
        _ => ApiVersionStatus.Supported,
    };

    private List<ApiVersion> VersionsWhere(Func<ApiVersionStatus, bool> predicate)
    {
        var now = _time.GetUtcNow();
        return _policies.Values.Where(p => predicate(StatusOf(p, now))).Select(p => p.Version).Order().ToList();
    }
}
