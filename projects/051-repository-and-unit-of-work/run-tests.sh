#!/usr/bin/env bash
# Runs the test suites. Prefers the real xUnit projects (`dotnet test`), which include the
# EF Core + SQLite contract run. If NuGet packages can't be restored (offline / locked-down
# network), it compiles the Shop.Tests sources against the bundled MiniXunit shim instead;
# EF Core is itself a NuGet package, so the EF suite is skipped in that mode.
# Usage: ./run-tests.sh [--offline]
set -euo pipefail
cd "$(dirname "$0")"

if [[ "${1:-}" != "--offline" ]] && dotnet restore RepositoryUnitOfWork.sln >/dev/null 2>&1; then
  echo "==> xUnit via dotnet test (in-memory + EF Core/SQLite)"
  exec dotnet test RepositoryUnitOfWork.sln --no-restore --nologo
fi

echo "==> NuGet unavailable or --offline: running Shop.Tests with the MiniXunit shim (EF Core suite skipped)"
# Domain, application and in-memory projects only need the base framework, so point
# restore at an empty local feed.
feed="$(mktemp -d)"
trap 'rm -rf "$feed"' EXIT
dotnet build tests/OfflineTestHost --nologo -v quiet -p:RestoreSources="$feed"
dotnet tests/OfflineTestHost/bin/Debug/net8.0/OfflineTestHost.dll
