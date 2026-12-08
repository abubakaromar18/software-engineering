using System.Text.RegularExpressions;
using Microsoft.AspNetCore.Http;

namespace ApiVersioning.Readers;

/// <summary>
/// URL versioning: <c>GET /v2/customers</c>. The most visible and cache-friendly scheme, and the
/// easiest to try in a browser, at the cost of a resource having one URL per version.
/// </summary>
/// <remarks>
/// Only <c>/v{digits}[.{digits}]</c> as the first segment counts, so <c>/videos</c> or
/// <c>/v2beta</c> are left alone and simply route (or 404) as normal paths.
/// </remarks>
public sealed partial class UrlSegmentApiVersionReader : IApiVersionReader
{
    public ApiVersionScheme Scheme => ApiVersionScheme.UrlSegment;

    public IReadOnlyList<string> Read(HttpRequest request)
    {
        ArgumentNullException.ThrowIfNull(request);
        var match = VersionPrefix().Match(request.Path.Value ?? string.Empty);
        return match.Success ? [match.Groups["version"].Value] : [];
    }

    /// <summary>
    /// Moves the <c>/v2</c> prefix from <see cref="HttpRequest.Path"/> to <see cref="HttpRequest.PathBase"/>.
    /// Routes are then declared once (<c>/customers</c>) for every scheme, and links built from
    /// <c>PathBase</c> (such as a <c>Location</c> header) keep the prefix the client used.
    /// </summary>
    public void OnVersionSelected(HttpContext context, ApiVersion version)
    {
        ArgumentNullException.ThrowIfNull(context);
        var request = context.Request;
        var match = VersionPrefix().Match(request.Path.Value ?? string.Empty);
        if (!match.Success)
        {
            return;
        }

        request.PathBase = request.PathBase.Add(new PathString(match.Value));
        var rest = request.Path.Value![match.Length..];
        request.Path = new PathString(rest.Length == 0 ? "/" : rest);
    }

    [GeneratedRegex(@"^/v(?<version>\d+(?:\.\d+)?)(?=/|$)", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant)]
    private static partial Regex VersionPrefix();
}
