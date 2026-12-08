using ApiVersioning;
using ApiVersioning.Routing;
using CustomerApi.Contracts.V1;
using CustomerApi.Domain;
using Microsoft.AspNetCore.Http.HttpResults;

namespace CustomerApi.Endpoints;

/// <summary>
/// v1 is frozen: read-only, bare arrays, empty 404s. It stays exactly as shipped until its
/// sunset; new behaviour only ever goes into new versions.
/// </summary>
public static class CustomersV1Endpoints
{
    public static readonly ApiVersion Version = new(1, 0);

    public static RouteGroupBuilder MapCustomersV1(this IEndpointRouteBuilder routes)
    {
        var group = routes.MapGroup("/customers").HasApiVersion(Version);

        group.MapGet("/", (ICustomerRepository repository) =>
            TypedResults.Ok(repository.List(0, int.MaxValue).Select(CustomerV1.From).ToList()));

        group.MapGet("/{id:guid}", Results<Ok<CustomerV1>, NotFound> (Guid id, ICustomerRepository repository) =>
            repository.Find(id) is { } customer ? TypedResults.Ok(CustomerV1.From(customer)) : TypedResults.NotFound());

        return group;
    }
}
