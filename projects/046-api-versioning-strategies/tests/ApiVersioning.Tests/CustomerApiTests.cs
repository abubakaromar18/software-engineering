using System.Net;
using System.Text.Json;
using ApiVersioning.Tests.Support;
using CustomerApi.Domain;
using Xunit;

namespace ApiVersioning.Tests;

/// <summary>End-to-end over real HTTP: the same resources through all three schemes.</summary>
public class CustomerApiTests : IAsyncLifetime
{
    private static readonly string AdaPath = $"/customers/{InMemoryCustomerRepository.AdaId}";

    private TestApi _api = null!;

    public async Task InitializeAsync() => _api = await TestApi.StartAsync();

    public async Task DisposeAsync() => await _api.DisposeAsync();

    // ---- Each scheme selects the right contract ----

    [Theory]
    [InlineData("/v1/customers", null, null)]
    [InlineData("/customers", "1.0", null)]
    [InlineData("/customers", null, "application/vnd.acme.v1+json")]
    [InlineData("/customers", null, "application/json; v=1")]
    public async Task V1_via_any_scheme_returns_a_bare_array_with_display_names(string path, string? header, string? accept)
    {
        using var response = await _api.GetAsync(path, header, accept);
        var body = await response.JsonAsync();

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Equal("1.0", response.Header("Api-Version"));
        Assert.Equal(JsonValueKind.Array, body.ValueKind);
        Assert.Equal("Ada Lovelace", body[0].GetProperty("name").GetString());
    }

    [Theory]
    [InlineData("/v2/customers", null, null)]
    [InlineData("/customers", "2", null)]
    [InlineData("/customers", null, "application/vnd.acme.v2+json")]
    public async Task V2_via_any_scheme_returns_a_page_with_structured_names(string path, string? header, string? accept)
    {
        using var response = await _api.GetAsync(path, header, accept);
        var body = await response.JsonAsync();

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Equal("2.0", response.Header("Api-Version"));
        Assert.Equal(3, body.GetProperty("total").GetInt32());
        var ada = body.GetProperty("items")[0];
        Assert.Equal("Ada", ada.GetProperty("name").GetProperty("given").GetString());
        Assert.Equal("platinum", ada.GetProperty("tier").GetString());
    }

    [Fact]
    public async Task No_version_gets_the_configured_default()
    {
        using var response = await _api.GetAsync("/customers");

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Equal("2.0", response.Header("Api-Version"));
    }

    [Fact]
    public async Task Agreeing_schemes_are_accepted()
    {
        using var response = await _api.GetAsync("/v2/customers", apiVersion: "2.0", accept: "application/vnd.acme.v2+json");

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
    }

    [Fact]
    public async Task Media_type_clients_get_the_vendor_type_echoed_back()
    {
        using var response = await _api.GetAsync(AdaPath, accept: "application/vnd.acme.v1+json");

        Assert.Equal("application/vnd.acme.v1+json; charset=utf-8", response.Header("Content-Type"));
    }

    [Fact]
    public async Task Other_schemes_keep_plain_json()
    {
        using var response = await _api.GetAsync("/v1" + AdaPath);

        Assert.Equal("application/json; charset=utf-8", response.Header("Content-Type"));
    }

    // ---- Advertising and lifecycle headers ----

    [Fact]
    public async Task Every_response_advertises_supported_and_deprecated_versions()
    {
        using var ok = await _api.GetAsync("/v2/customers");
        using var error = await _api.GetAsync("/v7/customers");

        foreach (var response in new[] { ok, error })
        {
            Assert.Equal("1.0, 2.0", response.Header(VersionHeaders.Supported));
            Assert.Equal("1.0", response.Header(VersionHeaders.Deprecated));
            Assert.Equal("Api-Version, Accept", response.Header("Vary"));
        }
    }

    [Fact]
    public async Task Deprecated_version_carries_deprecation_sunset_and_link()
    {
        using var response = await _api.GetAsync("/v1/customers");

        Assert.Equal("@1780272000", response.Header("Deprecation"));
        Assert.Equal("Wed, 30 Jun 2027 00:00:00 GMT", response.Header("Sunset"));
        Assert.Equal("<https://docs.example.com/api/migrations/1.0-to-2.0>; rel=\"deprecation\"; type=\"text/html\"", response.Header("Link"));
    }

    [Fact]
    public async Task Current_version_carries_no_lifecycle_headers()
    {
        using var response = await _api.GetAsync("/v2/customers");

        Assert.Null(response.Header("Deprecation"));
        Assert.Null(response.Header("Sunset"));
        Assert.Null(response.Header("Link"));
    }

    // ---- Rejections ----

    [Theory]
    [InlineData("/v3/customers", null, "UnsupportedApiVersion")]
    [InlineData("/customers", "latest", "InvalidApiVersion")]
    [InlineData("/v1/customers", "2.0", "AmbiguousApiVersion")]
    [InlineData("/customers", "1.0, 2.0", "AmbiguousApiVersion")]
    public async Task Bad_versions_are_400_problem_details_with_a_code(string path, string? header, string code)
    {
        using var response = await _api.GetAsync(path, header);
        var problem = await response.JsonAsync();

        Assert.Equal(HttpStatusCode.BadRequest, response.StatusCode);
        Assert.Equal("application/problem+json", response.Header("Content-Type"));
        Assert.Equal(code, problem.GetProperty("code").GetString());
    }

    [Theory]
    [InlineData("1.0", "application/vnd.acme.v2+json", HttpStatusCode.BadRequest)]
    [InlineData(null, "application/vnd.acme.v0.9+json", HttpStatusCode.Gone)]
    [InlineData(null, "application/vnd.acme.v7+json", HttpStatusCode.BadRequest)]
    public async Task Errors_are_problem_json_even_when_the_client_only_accepts_a_vendor_type(string? header, string accept, HttpStatusCode expected)
    {
        // Regression: ProblemDetails writers negotiate on Accept and refuse vendor types,
        // which used to turn these into 500s.
        using var response = await _api.GetAsync("/customers", header, accept);

        Assert.Equal(expected, response.StatusCode);
        Assert.Equal("application/problem+json", response.Header("Content-Type"));
    }

    [Fact]
    public async Task Retired_version_is_410_gone_and_points_at_what_is_supported()
    {
        using var response = await _api.GetAsync("/customers", apiVersion: "0.9");
        var problem = await response.JsonAsync();

        Assert.Equal(HttpStatusCode.Gone, response.StatusCode);
        Assert.Equal("RetiredApiVersion", problem.GetProperty("code").GetString());
        Assert.Contains("Supported: 1.0, 2.0", problem.GetProperty("detail").GetString()!);
        Assert.Equal("Wed, 31 Dec 2025 00:00:00 GMT", response.Header("Sunset"));
    }

    [Fact]
    public async Task Moving_the_clock_past_sunset_retires_v1_without_a_restart()
    {
        using (var before = await _api.GetAsync("/v1/customers"))
        {
            Assert.Equal(HttpStatusCode.OK, before.StatusCode);
        }

        _api.Clock.Now = new DateTimeOffset(2027, 7, 1, 0, 0, 0, TimeSpan.Zero);

        using var after = await _api.GetAsync("/v1/customers");
        Assert.Equal(HttpStatusCode.Gone, after.StatusCode);
        Assert.Equal("2.0", after.Header(VersionHeaders.Supported));
        Assert.Null(after.Header(VersionHeaders.Deprecated));
    }

    [Fact]
    public async Task Before_its_deprecation_date_v1_is_announced_but_not_listed_as_deprecated()
    {
        _api.Clock.Now = new DateTimeOffset(2026, 5, 1, 0, 0, 0, TimeSpan.Zero);

        using var response = await _api.GetAsync("/v1/customers");

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
        Assert.Null(response.Header(VersionHeaders.Deprecated));
        Assert.Equal("@1780272000", response.Header("Deprecation")); // a future date: advance notice
    }

    // ---- Routing: per-version endpoints, version-neutral endpoints ----

    [Fact]
    public async Task An_operation_that_only_exists_in_v2_is_404_in_v1()
    {
        const string body = """{"givenName":"Edsger","familyName":"Dijkstra","email":"ewd@example.com"}""";

        using var v1 = await _api.SendAsync(HttpMethod.Post, "/v1/customers", jsonBody: body);
        using var v2 = await _api.SendAsync(HttpMethod.Post, "/v2/customers", jsonBody: body);

        Assert.Equal(HttpStatusCode.NotFound, v1.StatusCode);
        Assert.Equal(HttpStatusCode.Created, v2.StatusCode);
    }

    [Theory]
    [InlineData("/v2/customers", null, "/v2/customers/")]
    [InlineData("/customers", "2.0", "/customers/")]
    public async Task Location_stays_in_the_scheme_the_client_used(string path, string? header, string expectedPrefix)
    {
        const string body = """{"givenName":"Barbara","familyName":"Liskov","email":"barbara@example.com","tier":"gold"}""";

        using var created = await _api.SendAsync(HttpMethod.Post, path, header, jsonBody: body);
        var location = created.Headers.Location!.OriginalString;
        using var fetched = await _api.GetAsync(location, header);
        var customer = await fetched.JsonAsync();

        Assert.StartsWith(expectedPrefix, location);
        Assert.Equal(HttpStatusCode.OK, fetched.StatusCode);
        Assert.Equal("Liskov", customer.GetProperty("name").GetProperty("family").GetString());
        Assert.Equal("gold", customer.GetProperty("tier").GetString());
    }

    [Fact]
    public async Task V2_validates_input_and_reports_conflicts()
    {
        using var invalid = await _api.SendAsync(HttpMethod.Post, "/v2/customers", jsonBody: """{"email":"nope"}""");
        var errors = (await invalid.JsonAsync()).GetProperty("errors");
        using var duplicate = await _api.SendAsync(HttpMethod.Post, "/v2/customers",
            jsonBody: """{"givenName":"Ada","familyName":"L","email":"ADA@example.com"}""");

        Assert.Equal(HttpStatusCode.BadRequest, invalid.StatusCode);
        Assert.True(errors.TryGetProperty("givenName", out _));
        Assert.True(errors.TryGetProperty("email", out _));
        Assert.Equal(HttpStatusCode.Conflict, duplicate.StatusCode);
    }

    [Fact]
    public async Task Not_found_differs_by_version_as_each_contract_promised()
    {
        var missing = $"/customers/{Guid.NewGuid()}";

        using var v1 = await _api.GetAsync("/v1" + missing);
        using var v2 = await _api.GetAsync("/v2" + missing);

        Assert.Equal(HttpStatusCode.NotFound, v1.StatusCode);
        Assert.Empty(await v1.Content.ReadAsStringAsync());
        Assert.Equal(HttpStatusCode.NotFound, v2.StatusCode);
        Assert.Equal("Customer not found", (await v2.JsonAsync()).GetProperty("title").GetString());
    }

    [Fact]
    public async Task V2_paging_is_validated()
    {
        using var page = await _api.GetAsync("/v2/customers?offset=1&limit=1");
        using var bad = await _api.GetAsync("/v2/customers?limit=500");
        var body = await page.JsonAsync();

        Assert.Equal("Grace", Assert.Single(body.GetProperty("items").EnumerateArray()).GetProperty("name").GetProperty("given").GetString());
        Assert.Equal(HttpStatusCode.BadRequest, bad.StatusCode);
    }

    [Theory]
    [InlineData("/v1/health")]
    [InlineData("/v2/health")]
    [InlineData("/health")]
    public async Task Version_neutral_endpoints_answer_for_every_version(string path)
    {
        using var response = await _api.GetAsync(path);

        Assert.Equal(HttpStatusCode.OK, response.StatusCode);
    }

    [Fact]
    public async Task Versions_endpoint_describes_the_lifecycle()
    {
        using var response = await _api.GetAsync("/versions");
        var versions = (await response.JsonAsync()).EnumerateArray().ToList();

        Assert.Equal(new[] { "0.9", "1.0", "2.0" }, versions.Select(v => v.GetProperty("version").GetString()));
        Assert.Equal(new[] { "retired", "deprecated", "supported" }, versions.Select(v => v.GetProperty("status").GetString()));
    }
}

/// <summary>Configuration variants that need their own host.</summary>
public class CustomerApiConfigurationTests
{
    [Fact]
    public async Task Strict_mode_requires_an_explicit_version()
    {
        await using var api = await TestApi.StartAsync(settings: new Dictionary<string, string?>
        {
            ["ApiVersioning:AssumeDefaultVersionWhenUnspecified"] = "false",
        });

        using var implicitVersion = await api.GetAsync("/customers");
        using var explicitVersion = await api.GetAsync("/customers", apiVersion: "2.0");

        Assert.Equal(HttpStatusCode.BadRequest, implicitVersion.StatusCode);
        Assert.Equal("ApiVersionUnspecified", (await implicitVersion.JsonAsync()).GetProperty("code").GetString());
        Assert.Equal(HttpStatusCode.OK, explicitVersion.StatusCode);
    }

    [Fact]
    public async Task Invalid_configuration_fails_at_startup_not_on_first_request()
    {
        await using var app = TestApi.Build(new ManualTimeProvider(TestApi.DefaultNow), new Dictionary<string, string?>
        {
            ["ApiVersioning:DefaultVersion"] = "9.0",
        });

        var ex = await Assert.ThrowsAsync<Microsoft.Extensions.Options.OptionsValidationException>(() => app.StartAsync());

        Assert.Contains("DefaultVersion 9.0", ex.Message);
    }
}
