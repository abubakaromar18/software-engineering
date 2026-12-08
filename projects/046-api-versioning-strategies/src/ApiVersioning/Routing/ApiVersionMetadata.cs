using Microsoft.AspNetCore.Builder;

namespace ApiVersioning.Routing;

/// <summary>
/// Endpoint metadata: the versions an endpoint implements. Endpoints without it are
/// version-neutral (health checks, discovery) and match every version.
/// </summary>
public sealed class ApiVersionMetadata
{
    public ApiVersionMetadata(IEnumerable<ApiVersion> versions)
    {
        ArgumentNullException.ThrowIfNull(versions);
        Versions = versions.ToHashSet();
        if (Versions.Count == 0)
        {
            throw new ArgumentException("At least one version is required.", nameof(versions));
        }
    }

    public IReadOnlySet<ApiVersion> Versions { get; }
}

public static class ApiVersionEndpointConventionBuilderExtensions
{
    /// <summary>
    /// Declares which versions an endpoint (or a whole route group) implements, e.g.
    /// <c>app.MapGroup("/customers").HasApiVersion(new(2, 0))</c>.
    /// </summary>
    public static TBuilder HasApiVersion<TBuilder>(this TBuilder builder, params ApiVersion[] versions)
        where TBuilder : IEndpointConventionBuilder =>
        builder.WithMetadata(new ApiVersionMetadata(versions));
}
