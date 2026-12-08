using ApiVersioning.Readers;
using ApiVersioning.Routing;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Routing;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.DependencyInjection.Extensions;
using Microsoft.Extensions.Options;

namespace ApiVersioning;

public static class ApiVersioningServiceCollectionExtensions
{
    /// <summary>
    /// Registers versioning with all three schemes enabled. Options bind from
    /// <paramref name="configuration"/> and are validated at startup.
    /// </summary>
    public static IServiceCollection AddApiVersioning(this IServiceCollection services, IConfiguration configuration)
    {
        ArgumentNullException.ThrowIfNull(configuration);
        services.AddOptions<ApiVersioningOptions>().Bind(configuration).ValidateOnStart();
        services.TryAddEnumerable(ServiceDescriptor.Singleton<IValidateOptions<ApiVersioningOptions>, ApiVersioningOptionsValidator>());
        services.TryAddSingleton(TimeProvider.System);
        services.AddProblemDetails();

        // Reader order only affects the order values appear in an "ambiguous" error message.
        services.AddSingleton<IApiVersionReader, UrlSegmentApiVersionReader>();
        services.AddSingleton<IApiVersionReader>(sp =>
            new HeaderApiVersionReader(sp.GetRequiredService<IOptions<ApiVersioningOptions>>().Value.HeaderName));
        services.AddSingleton<IApiVersionReader>(sp =>
            new MediaTypeApiVersionReader(sp.GetRequiredService<IOptions<ApiVersioningOptions>>().Value.MediaTypeVendor));

        services.AddSingleton<ApiVersionResolver>();
        services.AddSingleton<ApiVersionCatalog>();
        services.TryAddEnumerable(ServiceDescriptor.Singleton<MatcherPolicy, ApiVersionMatcherPolicy>());
        return services;
    }

    /// <summary>Adds <see cref="ApiVersioningMiddleware"/>. Call before <c>UseRouting</c>.</summary>
    public static IApplicationBuilder UseApiVersioning(this IApplicationBuilder app) =>
        app.UseMiddleware<ApiVersioningMiddleware>();
}
