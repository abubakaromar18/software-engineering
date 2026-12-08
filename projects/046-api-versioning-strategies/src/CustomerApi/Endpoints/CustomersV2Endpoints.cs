using ApiVersioning;
using ApiVersioning.Routing;
using CustomerApi.Contracts.V2;
using CustomerApi.Domain;
using Microsoft.AspNetCore.Http.HttpResults;

namespace CustomerApi.Endpoints;

/// <summary>v2: paged envelope, structured names, problem-details errors, and create.</summary>
public static class CustomersV2Endpoints
{
    public static readonly ApiVersion Version = new(2, 0);

    private const int DefaultLimit = 20;
    private const int MaxLimit = 100;

    public static RouteGroupBuilder MapCustomersV2(this IEndpointRouteBuilder routes)
    {
        var group = routes.MapGroup("/customers").HasApiVersion(Version);

        group.MapGet("/", Results<Ok<CustomerPageV2>, ValidationProblem> (ICustomerRepository repository, int? offset, int? limit) =>
        {
            var (o, l) = (offset ?? 0, limit ?? DefaultLimit);
            if (o < 0 || l is < 1 or > MaxLimit)
            {
                return TypedResults.ValidationProblem(new Dictionary<string, string[]>
                {
                    ["paging"] = [$"offset must be >= 0 and limit between 1 and {MaxLimit}."],
                });
            }

            var items = repository.List(o, l).Select(CustomerV2.From).ToList();
            return TypedResults.Ok(new CustomerPageV2(items, o, l, repository.Count()));
        });

        group.MapGet("/{id:guid}", Results<Ok<CustomerV2>, ProblemHttpResult> (Guid id, ICustomerRepository repository) =>
            repository.Find(id) is { } customer
                ? TypedResults.Ok(CustomerV2.From(customer))
                : TypedResults.Problem(statusCode: StatusCodes.Status404NotFound, title: "Customer not found", detail: $"No customer has id {id}."));

        group.MapPost("/", Results<Created<CustomerV2>, ValidationProblem, ProblemHttpResult> (CreateCustomerV2 body, ICustomerRepository repository, HttpRequest request) =>
        {
            var errors = body.Validate();
            if (errors.Count > 0)
            {
                return TypedResults.ValidationProblem(errors);
            }

            if (repository.TryAdd(body.ToDomain()) is not { } created)
            {
                return TypedResults.Problem(statusCode: StatusCodes.Status409Conflict, title: "Email already registered");
            }

            // PathBase carries the "/v2" prefix when the client used URL versioning, so the
            // Location points back into the same scheme the client is using.
            return TypedResults.Created($"{request.PathBase}/customers/{created.Id}", CustomerV2.From(created));
        });

        return group;
    }
}
