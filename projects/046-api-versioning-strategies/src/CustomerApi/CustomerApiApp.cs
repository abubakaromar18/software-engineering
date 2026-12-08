using System.Text.Json.Serialization;
using ApiVersioning;
using CustomerApi.Domain;
using CustomerApi.Endpoints;

namespace CustomerApi;

/// <summary>
/// Composition root. Exposed as a method (rather than top-level statements only) so tests can
/// build the real application with a fake clock and an ephemeral port.
/// </summary>
public static class CustomerApiApp
{
    public static WebApplication Build(WebApplicationOptions options, Action<WebApplicationBuilder>? configure = null)
    {
        var builder = WebApplication.CreateBuilder(options);

        builder.Services.AddApiVersioning(builder.Configuration.GetSection(ApiVersioningOptions.SectionName));
        builder.Services.AddSingleton<ICustomerRepository, InMemoryCustomerRepository>();
        builder.Services.ConfigureHttpJsonOptions(json =>
            json.SerializerOptions.Converters.Add(new JsonStringEnumConverter(System.Text.Json.JsonNamingPolicy.CamelCase)));

        configure?.Invoke(builder);

        var app = builder.Build();

        // Order matters: versioning may rewrite /v2/customers -> /customers, so it runs before routing.
        app.UseApiVersioning();
        app.UseRouting();

        // Version-neutral endpoints: no HasApiVersion, so they match any (valid) version.
        app.MapGet("/health", () => TypedResults.Ok(new { status = "ok" }));
        app.MapGet("/versions", (ApiVersionCatalog catalog) => TypedResults.Ok(catalog.Describe()));

        app.MapCustomersV1();
        app.MapCustomersV2();

        return app;
    }
}
