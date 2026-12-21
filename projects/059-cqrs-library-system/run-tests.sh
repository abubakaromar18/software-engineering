#!/usr/bin/env bash
# Runs the test suite. Prefers the real xUnit project (`dotnet test`). If NuGet packages
# can't be restored (offline / locked-down network), it compiles the same Library.Tests
# sources against the bundled MiniXunit shim and runs them by reflection instead.
# Nothing else needs NuGet: every production project uses only the base framework.
# Usage: ./run-tests.sh [--offline]
set -euo pipefail
cd "$(dirname "$0")"

if [[ "${1:-}" != "--offline" ]] && dotnet restore tests/Library.Tests >/dev/null 2>&1; then
  echo "==> xUnit via dotnet test"
  exec dotnet test tests/Library.Tests --no-restore --nologo
fi

echo "==> NuGet unavailable or --offline: running Library.Tests with the MiniXunit shim"
feed="$(mktemp -d)"
trap 'rm -rf "$feed"' EXIT
dotnet build tests/OfflineTestHost --nologo -v quiet -p:RestoreSources="$feed"
dotnet tests/OfflineTestHost/bin/Debug/net8.0/OfflineTestHost.dll
