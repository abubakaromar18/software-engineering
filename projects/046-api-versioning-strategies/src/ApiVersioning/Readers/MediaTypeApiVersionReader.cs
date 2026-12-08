using Microsoft.AspNetCore.Http;
using Microsoft.Net.Http.Headers;

namespace ApiVersioning.Readers;

/// <summary>
/// Media-type versioning (content negotiation). Two spellings are accepted:
/// <list type="bullet">
///   <item>a vendor type: <c>Accept: application/vnd.acme.v2+json</c></item>
///   <item>a parameter: <c>Accept: application/json; v=2.0</c></item>
/// </list>
/// The most REST-faithful scheme (the resource is the same; its representation is versioned),
/// but the hardest for clients to discover and to call from a browser address bar.
/// </summary>
public sealed class MediaTypeApiVersionReader : IApiVersionReader
{
    private const string JsonMediaType = "application/json";

    private readonly string _vendorPrefix;

    public MediaTypeApiVersionReader(string vendor, string parameterName = "v")
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(vendor);
        ArgumentException.ThrowIfNullOrWhiteSpace(parameterName);
        Vendor = vendor;
        ParameterName = parameterName;
        _vendorPrefix = $"vnd.{vendor}.v";
    }

    public string Vendor { get; }

    public string ParameterName { get; }

    public ApiVersionScheme Scheme => ApiVersionScheme.MediaType;

    /// <summary>
    /// <c>Accept</c> is a ranked preference list, not a single value, so the reader takes the
    /// highest-quality entry that names a version (ties: first listed). <c>q=0</c> means "not
    /// acceptable" and is ignored. Entries without a version (<c>*/*</c>) are skipped.
    /// </summary>
    public IReadOnlyList<string> Read(HttpRequest request)
    {
        ArgumentNullException.ThrowIfNull(request);
        if (!MediaTypeHeaderValue.TryParseList(request.Headers.Accept, out var accepted))
        {
            return [];
        }

        var best = accepted
            .Where(mediaType => (mediaType.Quality ?? 1.0) > 0)
            .Select(mediaType => (Quality: mediaType.Quality ?? 1.0, Version: ExtractVersion(mediaType)))
            .Where(candidate => candidate.Version is not null)
            .OrderByDescending(candidate => candidate.Quality) // OrderBy is stable: ties keep header order
            .FirstOrDefault();

        return best.Version is null ? [] : [best.Version];
    }

    /// <summary>
    /// Echoes the negotiated version back in <c>Content-Type</c> so the client can verify what it
    /// got (<c>application/vnd.acme.v2+json</c>). Problem responses keep their own media type.
    /// </summary>
    public void OnVersionSelected(HttpContext context, ApiVersion version)
    {
        ArgumentNullException.ThrowIfNull(context);
        var response = context.Response;
        response.OnStarting(() =>
        {
            if (MediaTypeHeaderValue.TryParse(response.ContentType, out var contentType)
                && contentType.MediaType.Equals(JsonMediaType, StringComparison.OrdinalIgnoreCase))
            {
                contentType.MediaType = FormatVendorMediaType(version);
                response.ContentType = contentType.ToString();
            }

            return Task.CompletedTask;
        });
    }

    public string FormatVendorMediaType(ApiVersion version) =>
        $"application/{_vendorPrefix}{version.ToCompactString()}+json";

    private string? ExtractVersion(MediaTypeHeaderValue mediaType)
    {
        var subType = mediaType.SubTypeWithoutSuffix;
        if (subType.StartsWith(_vendorPrefix, StringComparison.OrdinalIgnoreCase))
        {
            return subType.Subsegment(_vendorPrefix.Length).ToString();
        }

        var parameter = mediaType.Parameters.FirstOrDefault(p => p.Name.Equals(ParameterName, StringComparison.OrdinalIgnoreCase));
        return parameter?.Value.ToString();
    }
}
