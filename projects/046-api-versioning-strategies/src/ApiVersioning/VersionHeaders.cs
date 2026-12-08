using System.Globalization;
using Microsoft.Net.Http.Headers;

namespace ApiVersioning;

/// <summary>
/// Header names and value formats for advertising versions and their lifecycle.
/// Kept apart from the middleware so the exact wire formats are unit-testable.
/// </summary>
public static class VersionHeaders
{
    /// <summary>Every version currently served (de facto convention, also used by Asp.Versioning).</summary>
    public const string Supported = "api-supported-versions";

    /// <summary>Served versions that are deprecated.</summary>
    public const string Deprecated = "api-deprecated-versions";

    /// <summary>RFC 9745. Its value is a structured-field date: <c>@</c> + Unix seconds.</summary>
    public const string Deprecation = "Deprecation";

    /// <summary>RFC 8594. Its value is an IMF-fixdate (HTTP-date).</summary>
    public const string Sunset = "Sunset";

    /// <summary><c>@1780272000</c>. May be in the future, which announces an upcoming deprecation.</summary>
    public static string FormatDeprecation(DateTimeOffset when) =>
        "@" + when.ToUnixTimeSeconds().ToString(CultureInfo.InvariantCulture);

    /// <summary><c>Wed, 30 Jun 2027 00:00:00 GMT</c>.</summary>
    public static string FormatSunset(DateTimeOffset when) => HeaderUtilities.FormatDate(when);

    /// <summary><c>&lt;https://...&gt;; rel="deprecation"; type="text/html"</c> (RFC 9745 §3).</summary>
    public static string FormatDeprecationLink(Uri documentation)
    {
        ArgumentNullException.ThrowIfNull(documentation);
        return $"<{documentation.AbsoluteUri}>; rel=\"deprecation\"; type=\"text/html\"";
    }

    public static string FormatList(IEnumerable<ApiVersion> versions) => string.Join(", ", versions);
}
