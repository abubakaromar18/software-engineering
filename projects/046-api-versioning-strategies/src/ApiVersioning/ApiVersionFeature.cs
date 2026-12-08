using ApiVersioning.Readers;
using Microsoft.AspNetCore.Http;

namespace ApiVersioning;

/// <summary>The version selected for the current request, stored on <see cref="HttpContext.Features"/>.</summary>
public interface IApiVersionFeature
{
    ApiVersion Version { get; }

    /// <summary>Schemes the client used; empty when the default version was assumed.</summary>
    IReadOnlyList<ApiVersionScheme> Schemes { get; }

    bool IsDefaulted => Schemes.Count == 0;
}

internal sealed record ApiVersionFeature(ApiVersion Version, IReadOnlyList<ApiVersionScheme> Schemes) : IApiVersionFeature;

public static class ApiVersionHttpContextExtensions
{
    /// <summary>The version selected by <see cref="ApiVersioningMiddleware"/>, or <c>null</c> if it did not run.</summary>
    public static ApiVersion? GetRequestedApiVersion(this HttpContext context)
    {
        ArgumentNullException.ThrowIfNull(context);
        return context.Features.Get<IApiVersionFeature>()?.Version;
    }
}
