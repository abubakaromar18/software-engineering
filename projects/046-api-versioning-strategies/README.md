# 046 · API Versioning Strategies

**Stack:** C# 12 / ASP.NET Core 8 (minimal APIs) · **Level:** Intermediate · **Area:** API design

One Customers API, served in two versions through **three versioning schemes at once**: a URL
prefix (`/v2/customers`), a header (`Api-Version: 2.0`) and a media type
(`Accept: application/vnd.acme.v2+json`). Version lifecycles are driven by configuration: a
deprecated version announces itself with the standard `Deprecation`, `Sunset` and `Link` headers,
and once its sunset date passes it returns `410 Gone`. No redeploy needed.

The versioning machinery is a small library written from scratch on the ASP.NET Core shared
framework (no `Asp.Versioning` package). Building it by hand shows how the pieces fit: readers,
a resolver, a lifecycle catalog, middleware, and an endpoint-routing `MatcherPolicy`.

## What it demonstrates

| Concept | Where |
| --- | --- |
| Three versioning schemes behind one interface (Strategy pattern) | `Readers/IApiVersionReader` + URL, header and media-type readers |
| Versions as value objects (`2` == `2.0`, numeric sort: `10.0 > 9.0`) | `ApiVersion` |
| Explicit conflict handling instead of hidden precedence rules | `ApiVersionResolver` → `Ambiguous` result |
| A closed result type you can pattern-match on | `ApiVersionResolution` (Unspecified / Resolved / Invalid / Ambiguous) |
| Deprecation per RFC 9745, sunset per RFC 8594, `rel="deprecation"` links | `VersionHeaders`, `ApiVersioningMiddleware` |
| Time as a dependency (`TimeProvider`), so lifecycles are testable | `ApiVersionCatalog`; tests move a manual clock |
| Fail-fast configuration validation at startup | `ApiVersioningOptionsValidator` + `ValidateOnStart` |
| Extending endpoint routing: several endpoints share a template, one is picked per version | `Routing/ApiVersionMatcherPolicy` |
| One domain model, versioned *contracts* mapped at the edge | `Domain/Customer` → `Contracts/V1`, `Contracts/V2` |
| Problem Details (RFC 9457) for every versioning error, with a machine-readable `code` | `ApiVersioningMiddleware.RejectAsync` |

## Architecture

```mermaid
flowchart LR
    C[Client] -->|"/v2/customers<br/>Api-Version: 2.0<br/>Accept: vnd.acme.v2+json"| MW

    subgraph lib [ApiVersioning library]
      MW[ApiVersioningMiddleware] --> R[ApiVersionResolver]
      R --> U[UrlSegmentReader]
      R --> H[HeaderReader]
      R --> M[MediaTypeReader]
      MW --> CAT["ApiVersionCatalog<br/>(options + TimeProvider)"]
      MP[ApiVersionMatcherPolicy]
    end

    MW -->|"IApiVersionFeature = 2.0<br/>path /v2/customers → /customers"| RT[UseRouting]
    RT --> MP
    MP -->|"keeps endpoints with HasApiVersion(2.0)<br/>and version-neutral ones"| E2[V2 endpoints]
    MP -.-> E1[V1 endpoints]
    E1 & E2 --> D[(ICustomerRepository<br/>one domain model)]
```

Request flow:

1. **Advertise.** Every response, errors included, gets `api-supported-versions`,
   `api-deprecated-versions` and `Vary: Api-Version, Accept`.
2. **Read.** Each reader returns the raw values it finds. The resolver parses them and returns
   `Invalid` for a malformed value, `Ambiguous` for conflicting values, otherwise `Resolved`
   (schemes that agree are fine: `/v2` + `Api-Version: 2.0`).
3. **Default or reject.** No version → the configured default, or `400 ApiVersionUnspecified`
   in strict mode.
4. **Lifecycle.** The catalog computes status *now*: unknown → `400`, retired → `410 Gone`,
   deprecated → served with `Deprecation`/`Sunset`/`Link`.
5. **Normalize.** The schemes that contributed get a hook. The URL reader moves `/v2` from
   `Path` into `PathBase`. The media-type reader rewrites `Content-Type` to the vendor type.
6. **Route.** Routing sees only `/customers`. `ApiVersionMatcherPolicy` invalidates candidate
   endpoints whose `HasApiVersion(...)` doesn't include the requested version. If nothing is
   left, the result is 404 (e.g. `POST /v1/customers`, since create only exists in v2).

## Design decisions and trade-offs

- **All three schemes at once, conflicts are errors.** Clients pick what suits them (URLs for
  browsers and curl, headers for SDKs, media types for strict REST clients). A precedence rule
  ("URL wins") would silently hide client bugs, so `/v1` + `Api-Version: 2.0` returns
  `400 AmbiguousApiVersion`. The cost is that a proxy injecting a default header could cause
  surprising 400s.
- **URL prefix moved to `PathBase`, not a route parameter.** Routes are declared once
  (`/customers`) for every scheme, and `PathBase`-relative links (the `Location` of a create)
  keep the prefix the client used: `/v2/customers/{id}` vs `/customers/{id}`. The trade-off is
  that versioning must run *before* `UseRouting`, so it can't know whether an endpoint is
  version-neutral. That's why `/v9/health` is still a 400.
- **Media type: highest-`q` versioned entry wins.** `Accept` is a preference list, not a value,
  so `vnd.acme.v1+json;q=0.5, vnd.acme.v2+json` means "v2, or v1 if you must". It is treated as
  negotiation, not ambiguity. `q=0` entries are ignored.
- **Status is computed, not stored.** `Deprecated`/`Sunset` are instants in config. The catalog
  evaluates them per request via `TimeProvider`, so v1 retires at midnight on its sunset date on
  every replica with no deploy, and tests just move the clock.
- **`410 Gone` for retired, `400` for unknown.** A retired version was valid once. The client
  must migrate, not fix a typo, and the response says what is supported and links the guide.
- **The `Deprecation` header is sent even before the date.** RFC 9745 allows a future date as
  advance notice. The version only appears in `api-deprecated-versions` once the date passes.
- **One domain model, per-version contracts.** `Customer` knows nothing about versions. v1 and v2
  are thin mapping records. Adding v3 means adding a contract and an endpoint group, not
  touching the domain or v1. v1 is frozen exactly as shipped (bare arrays, empty 404s) because
  "fixing" it would be a breaking change too.
- **Default version = latest (`2.0`).** That's convenient for new clients, but it means
  unversioned clients silently move when the default changes. Strict mode
  (`AssumeDefaultVersionWhenUnspecified: false`) avoids that at the cost of friction.
- **Errors bypass content negotiation when needed.** ASP.NET's problem-details writers decline
  to answer an `Accept: application/vnd.acme.v2+json` request. The middleware falls back to
  writing `application/problem+json` directly, because a version error must always be readable.
  (A test pins this. The first version of the code returned 500 here.)

## Project layout

```
src/ApiVersioning/                 the library (shared framework only, no packages)
  ApiVersion.cs                    value object: parse, compare, format
  Readers/                         IApiVersionReader + UrlSegment / Header / MediaType readers
  ApiVersionResolver.cs            reconciles readers → Resolved | Invalid | Ambiguous | Unspecified
  ApiVersioningOptions.cs          config model + startup validator
  ApiVersionCatalog.cs             lifecycle status at "now" (TimeProvider)
  ApiVersioningMiddleware.cs       resolve, reject, advertise, normalize
  VersionHeaders.cs                RFC 9745 / RFC 8594 header formats
  Routing/                         HasApiVersion(...) metadata + ApiVersionMatcherPolicy
  ApiVersioningServiceCollectionExtensions.cs   AddApiVersioning / UseApiVersioning
src/CustomerApi/                   sample API (composition root in CustomerApiApp.cs)
  Domain/                          Customer, ICustomerRepository, in-memory store
  Contracts/V1.cs, V2.cs           versioned DTOs mapped from the domain
  Endpoints/                       CustomersV1Endpoints, CustomersV2Endpoints
  appsettings.json                 versions 0.9 (retired), 1.0 (deprecated), 2.0 (current)
tests/ApiVersioning.Tests/         xUnit: unit tests + end-to-end tests over real HTTP (106 cases)
tests/OfflineTestHost/             runs the same test files without NuGet (see below)
```

## Build, run, test

Requires the .NET 8 SDK.

```bash
dotnet build ApiVersioningStrategies.sln
dotnet run --project src/CustomerApi --urls http://localhost:5099
dotnet test                       # standard xUnit run
./run-tests.sh                    # same suite; falls back to offline mode if NuGet is unreachable
```

The end-to-end tests start the real application on Kestrel at an ephemeral loopback port,
with the shipped `appsettings.json` and a manual `TimeProvider` (fixed at 2026-12-01, so they
don't start failing when v1's real sunset date arrives).

**About the offline test host.** This project was built in a sandbox where `api.nuget.org` was
blocked, so the xUnit packages couldn't be restored. Rather than skip tests,
`tests/OfflineTestHost` compiles the *same* `*.cs` test files against `MiniXunit.cs`, a small
shim implementing just the `[Fact]`/`[Theory]`/`IAsyncLifetime`/`Assert` subset the suite uses,
and runs them by reflection with a fresh test-class instance per case. The application and library
use only the ASP.NET Core shared framework, so they need no packages at all. `run-tests.sh` picks
the shim automatically when restore fails. All 106 cases pass under it:

```text
==> NuGet unavailable or --offline: running the suite with the MiniXunit shim
Passed: 106, Failed: 0, Total: 106 (898 ms)
```

## Example usage

The same customer, three ways (v1):

```bash
curl -i localhost:5099/v1/customers/8a1c3f0e-0001-4c5e-9a1b-000000000001
curl -i -H 'Api-Version: 1.0' localhost:5099/customers/8a1c3f0e-0001-4c5e-9a1b-000000000001
curl -i -H 'Accept: application/vnd.acme.v1+json' localhost:5099/customers/8a1c3f0e-0001-4c5e-9a1b-000000000001
```

```http
HTTP/1.1 200 OK
Content-Type: application/vnd.acme.v1+json; charset=utf-8
Vary: Api-Version, Accept
api-supported-versions: 1.0, 2.0
api-deprecated-versions: 1.0
Api-Version: 1.0
Deprecation: @1780272000
Link: <https://docs.example.com/api/migrations/1.0-to-2.0>; rel="deprecation"; type="text/html"
Sunset: Wed, 30 Jun 2027 00:00:00 GMT

{"id":"8a1c3f0e-0001-4c5e-9a1b-000000000001","name":"Ada Lovelace","email":"ada@example.com"}
```

v2 (also the default when no version is given): a page envelope and structured names.

```bash
curl -s localhost:5099/customers?limit=1
```

```json
{"items":[{"id":"8a1c3f0e-0001-4c5e-9a1b-000000000001","name":{"given":"Ada","family":"Lovelace"},
  "email":"ada@example.com","tier":"platinum","customerSince":"2019-03-14"}],"offset":0,"limit":1,"total":3}
```

Create (v2 only). `Location` stays in the client's scheme:

```bash
curl -i -X POST localhost:5099/v2/customers -H 'Content-Type: application/json' \
  -d '{"givenName":"Barbara","familyName":"Liskov","email":"b@example.com","tier":"gold"}'
# HTTP/1.1 201 Created
# Location: /v2/customers/cdec7c3a-0a7f-41fb-93d0-0f371e550fe7
```

Errors:

```bash
curl -s -H 'Api-Version: 0.9' localhost:5099/customers     # 410
{"type":"https://example.com/problems/RetiredApiVersion","title":"API version retired","status":410,
 "detail":"Version 0.9 was retired on 2025-12-31. Supported: 1.0, 2.0.","code":"RetiredApiVersion"}

curl -s -H 'Api-Version: 3.0' localhost:5099/customers     # 400 UnsupportedApiVersion
curl -s -H 'Api-Version: 2.0' localhost:5099/v1/customers  # 400 AmbiguousApiVersion
curl -s -X POST localhost:5099/v1/customers ...            # 404: create doesn't exist in v1
```

Discovery (version-neutral):

```bash
curl -s localhost:5099/versions
[{"version":"0.9","status":"retired",...},{"version":"1.0","status":"deprecated",
  "deprecated":"2026-06-01T00:00:00+00:00","sunset":"2027-06-30T00:00:00+00:00",...},
 {"version":"2.0","status":"supported",...}]
```

## Configuration

```json
"ApiVersioning": {
  "DefaultVersion": "2.0",
  "AssumeDefaultVersionWhenUnspecified": true,
  "HeaderName": "Api-Version",
  "MediaTypeVendor": "acme",
  "Versions": [
    { "Version": "1.0", "Deprecated": "2026-06-01T00:00:00Z", "Sunset": "2027-06-30T00:00:00Z",
      "Documentation": "https://docs.example.com/api/migrations/1.0-to-2.0" },
    { "Version": "2.0" }
  ]
}
```

Startup fails with an `OptionsValidationException` if the default isn't a configured version,
versions are duplicated (`2` and `2.0` count as the same), a sunset precedes its deprecation, or
the vendor contains whitespace.

## Possible extensions

- **405 / 400 instead of 404** when the path exists in another version, listing the versions
  that *do* implement it.
- **Query-string reader** (`?api-version=2.0`, Azure-style). It's one more `IApiVersionReader`.
- **Per-endpoint deprecation** (deprecate one operation, not a whole version) via metadata
  consumed in the matcher policy.
- **OpenAPI document per version**, generated from the `HasApiVersion` metadata.
- **Usage telemetry per version** (a counter tagged with the version and scheme) to know when
  it's safe to sunset.
- **Minor-version compatibility:** let a `2.1` request fall back to `2.0` endpoints when no
  `2.1`-specific handler exists.
