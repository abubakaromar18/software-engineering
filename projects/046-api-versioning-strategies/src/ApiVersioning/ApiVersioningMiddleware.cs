using ApiVersioning.Readers;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc;
using Microsoft.Extensions.Logging;
using Microsoft.Extensions.Options;

namespace ApiVersioning;

/// <summary>
/// Resolves the requested version before routing, rejects requests that name a bad, unknown or
/// retired version, advertises the version landscape on every response, and records the chosen
/// version in <see cref="IApiVersionFeature"/> for <see cref="Routing.ApiVersionMatcherPolicy"/>.
/// </summary>
/// <remarks>
/// It must run <b>before</b> <c>UseRouting</c>: the URL scheme rewrites <c>/v2/customers</c> to
/// <c>/customers</c>, and the route table only ever sees the version-free path.
/// </remarks>
public sealed partial class ApiVersioningMiddleware
{
    private readonly RequestDelegate _next;
    private readonly ApiVersionResolver _resolver;
    private readonly ApiVersionCatalog _catalog;
    private readonly IProblemDetailsService _problems;
    private readonly ILogger<ApiVersioningMiddleware> _logger;
    private readonly string _headerName;

    public ApiVersioningMiddleware(
        RequestDelegate next,
        ApiVersionResolver resolver,
        ApiVersionCatalog catalog,
        IProblemDetailsService problems,
        IOptions<ApiVersioningOptions> options,
        ILogger<ApiVersioningMiddleware> logger)
    {
        ArgumentNullException.ThrowIfNull(options);
        _next = next;
        _resolver = resolver;
        _catalog = catalog;
        _problems = problems;
        _logger = logger;
        _headerName = options.Value.HeaderName;
    }

    public async Task InvokeAsync(HttpContext context)
    {
        ArgumentNullException.ThrowIfNull(context);
        AdvertiseVersions(context.Response); // on errors too: a 400 should tell the client what *is* valid

        ApiVersion version;
        IReadOnlyList<IApiVersionReader> sources;
        switch (_resolver.Resolve(context.Request))
        {
            case ApiVersionResolution.Resolved resolved:
                (version, sources) = (resolved.Version, resolved.Sources);
                break;

            case ApiVersionResolution.Unspecified when _catalog.AssumeDefaultVersionWhenUnspecified:
                (version, sources) = (_catalog.DefaultVersion, []);
                break;

            case ApiVersionResolution.Unspecified:
                await RejectAsync(context, StatusCodes.Status400BadRequest, "ApiVersionUnspecified",
                    "API version required",
                    $"Specify a version with a /v{{n}} URL prefix, the {_headerName} header, or an Accept media type.");
                return;

            case ApiVersionResolution.Invalid invalid:
                await RejectAsync(context, StatusCodes.Status400BadRequest, "InvalidApiVersion",
                    "Invalid API version",
                    $"'{invalid.RawValue}' (from {invalid.Scheme}) is not a valid version; use major[.minor], e.g. 2 or 2.0.");
                return;

            case ApiVersionResolution.Ambiguous ambiguous:
                await RejectAsync(context, StatusCodes.Status400BadRequest, "AmbiguousApiVersion",
                    "Ambiguous API version",
                    $"The request names conflicting versions: {string.Join(", ", ambiguous.Values)}.");
                return;

            default:
                throw new InvalidOperationException("Unhandled version resolution.");
        }

        switch (_catalog.StatusOf(version))
        {
            case ApiVersionStatus.Unknown:
                await RejectAsync(context, StatusCodes.Status400BadRequest, "UnsupportedApiVersion",
                    "Unsupported API version",
                    $"Version {version} does not exist. Supported: {VersionHeaders.FormatList(_catalog.ServedVersions())}.");
                return;

            case ApiVersionStatus.Retired:
                // 410 rather than 400: the request was valid once, and the client must migrate, not fix a typo.
                AddLifecycleHeaders(context.Response, version);
                await RejectAsync(context, StatusCodes.Status410Gone, "RetiredApiVersion",
                    "API version retired",
                    $"Version {version} was retired on {_catalog.Find(version)!.Sunset:yyyy-MM-dd}. Supported: {VersionHeaders.FormatList(_catalog.ServedVersions())}.");
                return;
        }

        context.Features.Set<IApiVersionFeature>(new ApiVersionFeature(version, sources.Select(s => s.Scheme).ToList()));
        context.Response.Headers[_headerName] = version.ToString();
        AddLifecycleHeaders(context.Response, version);
        foreach (var source in sources)
        {
            source.OnVersionSelected(context, version);
        }

        await _next(context);
    }

    private void AdvertiseVersions(HttpResponse response)
    {
        response.Headers[VersionHeaders.Supported] = VersionHeaders.FormatList(_catalog.ServedVersions());
        var deprecated = _catalog.DeprecatedVersions();
        if (deprecated.Count > 0)
        {
            response.Headers[VersionHeaders.Deprecated] = VersionHeaders.FormatList(deprecated);
        }

        // The same URL returns different bodies depending on these request headers.
        response.Headers.Append("Vary", $"{_headerName}, Accept");
    }

    private void AddLifecycleHeaders(HttpResponse response, ApiVersion version)
    {
        if (_catalog.Find(version) is not { } policy)
        {
            return;
        }

        if (policy.Deprecated is { } deprecated)
        {
            response.Headers[VersionHeaders.Deprecation] = VersionHeaders.FormatDeprecation(deprecated);
            if (policy.Documentation is { } docs)
            {
                response.Headers.Append("Link", VersionHeaders.FormatDeprecationLink(docs));
            }
        }

        if (policy.Sunset is { } sunset)
        {
            response.Headers[VersionHeaders.Sunset] = VersionHeaders.FormatSunset(sunset);
        }
    }

    private async Task RejectAsync(HttpContext context, int status, string code, string title, string detail)
    {
        LogRejected(_logger, code, context.Request.Path);
        context.Response.StatusCode = status;
        var problem = new ProblemDetails
        {
            Status = status,
            Title = title,
            Detail = detail,
            Type = $"https://example.com/problems/{code}",
            Extensions = { ["code"] = code },
        };

        // The registered writers negotiate on Accept and decline a vendor type such as
        // application/vnd.acme.v2+json. A versioning error must still be readable, so fall back
        // to writing application/problem+json directly instead of failing with a 500.
        if (!await _problems.TryWriteAsync(new ProblemDetailsContext { HttpContext = context, ProblemDetails = problem }))
        {
            await TypedResults.Problem(problem).ExecuteAsync(context);
        }
    }

    [LoggerMessage(Level = LogLevel.Debug, Message = "Rejected request with {Code} for {Path}")]
    private static partial void LogRejected(ILogger logger, string code, PathString path);
}
