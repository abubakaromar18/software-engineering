using System.Globalization;

namespace ApiVersioning;

/// <summary>
/// A <c>major.minor</c> API version. Versions are value objects: they compare by value, sort
/// numerically (so 10.0 comes after 9.0, unlike string sorting), and render canonically as
/// <c>"2.0"</c> no matter whether the client sent <c>"2"</c> or <c>"2.0"</c>.
/// </summary>
public readonly record struct ApiVersion : IComparable<ApiVersion>
{
    // Generous but bounded: keeps parsing allocation-free and rejects absurd input like "v99999999999".
    private const int MaxComponentDigits = 4;

    public ApiVersion(int major, int minor = 0)
    {
        ArgumentOutOfRangeException.ThrowIfNegative(major);
        ArgumentOutOfRangeException.ThrowIfNegative(minor);
        Major = major;
        Minor = minor;
    }

    public int Major { get; }

    public int Minor { get; }

    /// <summary>Parses <c>"2"</c> or <c>"2.1"</c>. Signs, whitespace inside the value and extra parts are rejected.</summary>
    public static bool TryParse(string? text, out ApiVersion version)
    {
        version = default;
        if (string.IsNullOrWhiteSpace(text))
        {
            return false;
        }

        var span = text.AsSpan().Trim();
        var dot = span.IndexOf('.');
        var majorPart = dot < 0 ? span : span[..dot];
        var minorPart = dot < 0 ? "0".AsSpan() : span[(dot + 1)..];

        if (!TryParseComponent(majorPart, out var major) || !TryParseComponent(minorPart, out var minor))
        {
            return false;
        }

        version = new ApiVersion(major, minor);
        return true;
    }

    public static ApiVersion Parse(string text) =>
        TryParse(text, out var version)
            ? version
            : throw new FormatException($"'{text}' is not a valid API version; expected major[.minor], e.g. 2 or 2.1.");

    public int CompareTo(ApiVersion other) =>
        Major != other.Major ? Major.CompareTo(other.Major) : Minor.CompareTo(other.Minor);

    public static bool operator <(ApiVersion left, ApiVersion right) => left.CompareTo(right) < 0;

    public static bool operator >(ApiVersion left, ApiVersion right) => left.CompareTo(right) > 0;

    public static bool operator <=(ApiVersion left, ApiVersion right) => left.CompareTo(right) <= 0;

    public static bool operator >=(ApiVersion left, ApiVersion right) => left.CompareTo(right) >= 0;

    /// <summary>Canonical form, always with a minor component: <c>"2.0"</c>.</summary>
    public override string ToString() => string.Create(CultureInfo.InvariantCulture, $"{Major}.{Minor}");

    /// <summary>Compact form used inside media types and URLs: <c>"2"</c> for 2.0, <c>"2.1"</c> otherwise.</summary>
    public string ToCompactString() =>
        Minor == 0 ? Major.ToString(CultureInfo.InvariantCulture) : ToString();

    private static bool TryParseComponent(ReadOnlySpan<char> text, out int value)
    {
        value = 0;
        return text.Length is > 0 and <= MaxComponentDigits
            && int.TryParse(text, NumberStyles.None, CultureInfo.InvariantCulture, out value);
    }
}
