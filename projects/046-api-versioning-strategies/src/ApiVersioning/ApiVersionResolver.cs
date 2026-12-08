using ApiVersioning.Readers;
using Microsoft.AspNetCore.Http;

namespace ApiVersioning;

/// <summary>The outcome of reading a version from a request. A closed set: match on the subtype.</summary>
public abstract record ApiVersionResolution
{
    private ApiVersionResolution()
    {
    }

    /// <summary>No scheme carried a version.</summary>
    public sealed record Unspecified : ApiVersionResolution;

    /// <summary>One version, possibly stated by several schemes that agree.</summary>
    public sealed record Resolved(ApiVersion Version, IReadOnlyList<IApiVersionReader> Sources) : ApiVersionResolution;

    /// <summary>A value that is not <c>major[.minor]</c>.</summary>
    public sealed record Invalid(string RawValue, ApiVersionScheme Scheme) : ApiVersionResolution;

    /// <summary>Two or more different versions were requested; guessing would hide a client bug.</summary>
    public sealed record Ambiguous(IReadOnlyList<string> Values) : ApiVersionResolution;
}

/// <summary>
/// Runs every configured reader and reconciles what they found. All schemes are accepted at once,
/// so a client can use whichever suits it; contradictions are an error, not a precedence rule.
/// </summary>
public sealed class ApiVersionResolver(IEnumerable<IApiVersionReader> readers)
{
    private readonly IReadOnlyList<IApiVersionReader> _readers = readers.ToList();

    public ApiVersionResolution Resolve(HttpRequest request)
    {
        ArgumentNullException.ThrowIfNull(request);
        var found = new List<(IApiVersionReader Reader, ApiVersion Version, string Raw)>();

        foreach (var reader in _readers)
        {
            foreach (var raw in reader.Read(request))
            {
                if (!ApiVersion.TryParse(raw, out var version))
                {
                    return new ApiVersionResolution.Invalid(raw, reader.Scheme);
                }

                found.Add((reader, version, raw));
            }
        }

        if (found.Count == 0)
        {
            return new ApiVersionResolution.Unspecified();
        }

        // "2" and "2.0" are the same version, so compare parsed values, not raw strings.
        if (found.Select(f => f.Version).Distinct().Skip(1).Any())
        {
            return new ApiVersionResolution.Ambiguous(found.Select(f => $"{f.Raw} ({f.Reader.Scheme})").ToList());
        }

        return new ApiVersionResolution.Resolved(found[0].Version, found.Select(f => f.Reader).Distinct().ToList());
    }
}
