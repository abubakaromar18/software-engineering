using Microsoft.AspNetCore.Http;

namespace ApiVersioning.Readers;

/// <summary>Where in the request a version was found.</summary>
public enum ApiVersionScheme
{
    UrlSegment,
    Header,
    MediaType,
}

/// <summary>
/// One versioning scheme. A reader extracts raw version strings from a request (parsing and
/// validation are the resolver's job, so every scheme reports errors the same way) and owns any
/// request/response conventions specific to its scheme.
/// </summary>
public interface IApiVersionReader
{
    ApiVersionScheme Scheme { get; }

    /// <summary>Raw version values found in the request; empty when this scheme was not used.</summary>
    IReadOnlyList<string> Read(HttpRequest request);

    /// <summary>
    /// Called once the version is accepted, only for readers that contributed it. Lets a scheme
    /// adjust the request (strip a URL prefix) or response (echo a vendor media type).
    /// </summary>
    void OnVersionSelected(HttpContext context, ApiVersion version)
    {
    }
}
