using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Routing;
using Microsoft.AspNetCore.Routing.Matching;

namespace ApiVersioning.Routing;

/// <summary>
/// Plugs version selection into endpoint routing. Several endpoints may share one template
/// (<c>GET /customers</c> for v1 and v2); routing finds them all as candidates and this policy
/// invalidates those that don't implement the requested version. Without it, routing would
/// throw an <c>AmbiguousMatchException</c>.
/// </summary>
/// <remarks>
/// If no candidate survives, routing produces a 404: the path exists, but not in this version
/// (for example <c>POST /v1/customers</c>, which only v2 offers).
/// </remarks>
internal sealed class ApiVersionMatcherPolicy : MatcherPolicy, IEndpointSelectorPolicy
{
    // After the built-in policies (HTTP method, host), which narrow candidates more cheaply.
    public override int Order => 1000;

    public bool AppliesToEndpoints(IReadOnlyList<Endpoint> endpoints)
    {
        ArgumentNullException.ThrowIfNull(endpoints);
        return endpoints.Any(e => e.Metadata.GetMetadata<ApiVersionMetadata>() is not null);
    }

    public Task ApplyAsync(HttpContext httpContext, CandidateSet candidates)
    {
        ArgumentNullException.ThrowIfNull(httpContext);
        ArgumentNullException.ThrowIfNull(candidates);
        var requested = httpContext.GetRequestedApiVersion();

        for (var i = 0; i < candidates.Count; i++)
        {
            if (!candidates.IsValidCandidate(i))
            {
                continue;
            }

            var metadata = candidates[i].Endpoint.Metadata.GetMetadata<ApiVersionMetadata>();
            if (metadata is null)
            {
                continue; // version-neutral
            }

            // No version means the middleware didn't run (misconfigured pipeline); fail closed.
            if (requested is not { } version || !metadata.Versions.Contains(version))
            {
                candidates.SetValidity(i, false);
            }
        }

        return Task.CompletedTask;
    }
}
