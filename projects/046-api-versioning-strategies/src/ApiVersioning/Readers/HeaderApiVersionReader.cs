using Microsoft.AspNetCore.Http;

namespace ApiVersioning.Readers;

/// <summary>
/// Header versioning: <c>Api-Version: 2.0</c>. URLs stay stable across versions, but the
/// version is invisible in links and logs, and shared caches must honour <c>Vary</c>.
/// </summary>
public sealed class HeaderApiVersionReader : IApiVersionReader
{
    public HeaderApiVersionReader(string headerName)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(headerName);
        HeaderName = headerName;
    }

    public string HeaderName { get; }

    public ApiVersionScheme Scheme => ApiVersionScheme.Header;

    /// <summary>
    /// Returns every value, including comma-separated and repeated headers, so the resolver can
    /// reject <c>Api-Version: 1.0, 2.0</c> as ambiguous rather than silently taking the first.
    /// </summary>
    public IReadOnlyList<string> Read(HttpRequest request)
    {
        ArgumentNullException.ThrowIfNull(request);
        return request.Headers[HeaderName]
            .SelectMany(value => (value ?? string.Empty).Split(',', StringSplitOptions.TrimEntries | StringSplitOptions.RemoveEmptyEntries))
            .ToList();
    }
}
