using System.Net.Http.Headers;
using System.Text.Json;
using CustomerApi;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;

namespace ApiVersioning.Tests.Support;

/// <summary>A clock the test controls.</summary>
public sealed class ManualTimeProvider(DateTimeOffset now) : TimeProvider
{
    public DateTimeOffset Now { get; set; } = now;

    public override DateTimeOffset GetUtcNow() => Now;
}

/// <summary>
/// Runs the real <see cref="CustomerApiApp"/> on Kestrel at an ephemeral loopback port, with the
/// shipped appsettings.json and a manual clock. Real sockets (rather than TestServer) keep the
/// suite free of NuGet-only dependencies and exercise the full HTTP stack.
/// </summary>
internal sealed class TestApi : IAsyncDisposable
{
    /// <summary>v1 deprecated (2026-06-01), not yet sunset (2027-06-30); 0.9 retired.</summary>
    public static readonly DateTimeOffset DefaultNow = new(2026, 12, 1, 12, 0, 0, TimeSpan.Zero);

    private readonly WebApplication _app;

    private TestApi(WebApplication app, HttpClient client, ManualTimeProvider clock)
    {
        _app = app;
        Client = client;
        Clock = clock;
    }

    public HttpClient Client { get; }

    public ManualTimeProvider Clock { get; }

    public static WebApplication Build(ManualTimeProvider clock, IReadOnlyDictionary<string, string?>? settings = null) =>
        CustomerApiApp.Build(
            new WebApplicationOptions { ContentRootPath = AppContext.BaseDirectory, EnvironmentName = "Testing" },
            builder =>
            {
                builder.WebHost.UseUrls("http://127.0.0.1:0");
                builder.Logging.ClearProviders();
                builder.Services.AddSingleton<TimeProvider>(clock);
                foreach (var (key, value) in settings ?? new Dictionary<string, string?>())
                {
                    builder.Configuration[key] = value;
                }
            });

    public static async Task<TestApi> StartAsync(DateTimeOffset? now = null, IReadOnlyDictionary<string, string?>? settings = null)
    {
        var clock = new ManualTimeProvider(now ?? DefaultNow);
        var app = Build(clock, settings);
        await app.StartAsync();
        var client = new HttpClient(new SocketsHttpHandler { UseProxy = false }) { BaseAddress = new Uri(app.Urls.First()) };
        return new TestApi(app, client, clock);
    }

    public Task<HttpResponseMessage> GetAsync(string path, string? apiVersion = null, string? accept = null) =>
        SendAsync(HttpMethod.Get, path, apiVersion, accept);

    public async Task<HttpResponseMessage> SendAsync(HttpMethod method, string path, string? apiVersion = null, string? accept = null, string? jsonBody = null)
    {
        using var request = new HttpRequestMessage(method, path);
        if (apiVersion is not null)
        {
            request.Headers.TryAddWithoutValidation("Api-Version", apiVersion);
        }

        if (accept is not null)
        {
            request.Headers.TryAddWithoutValidation("Accept", accept);
        }

        if (jsonBody is not null)
        {
            request.Content = new StringContent(jsonBody, new MediaTypeHeaderValue("application/json"));
        }

        return await Client.SendAsync(request);
    }

    public async ValueTask DisposeAsync()
    {
        Client.Dispose();
        await _app.StopAsync();
        await _app.DisposeAsync();
    }
}

internal static class HttpResponseExtensions
{
    /// <summary>A response or content header, multiple values joined with ", "; <c>null</c> if absent.</summary>
    public static string? Header(this HttpResponseMessage response, string name) =>
        response.Headers.TryGetValues(name, out var values) || response.Content.Headers.TryGetValues(name, out values)
            ? string.Join(", ", values)
            : null;

    public static async Task<JsonElement> JsonAsync(this HttpResponseMessage response)
    {
        using var document = JsonDocument.Parse(await response.Content.ReadAsStringAsync());
        return document.RootElement.Clone();
    }
}
