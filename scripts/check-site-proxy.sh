#!/usr/bin/env bash
# Builds the site with base path /investments and runs the site tests against the real backend.
# Needs npm ci in frontend/ first. Fails if the tests were skipped or none ran.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
(cd "$root/frontend" && NEXT_PUBLIC_BASE_PATH=/investments npm run build)
# The image starts start.cjs, which sets the limits and loads server.js, so the tests run it the same way.
cp "$root/frontend/start.cjs" "$root/frontend/.next/standalone/start.cjs"

log="$(mktemp)"
trap 'rm -f "$log"' EXIT
# The key and its hash are made the way the docs say. printf keeps the trailing newline out of the hash.
KEY="$(openssl rand -hex 32)"
HASH="$(printf '%s' "$KEY" | shasum -a 256 | cut -d' ' -f1)"
(cd "$root/backend" && SITE_SERVER_JS="$root/frontend/.next/standalone/start.cjs" \
  SITE_MCP_KEY="$KEY" SITE_MCP_KEY_SHA256="$HASH" \
  go test -count=1 -v -run '^TestSite' ./cmd/api/) | tee "$log"

if grep -q -- '--- SKIP' "$log"; then
  echo "site tests were skipped" >&2
  exit 1
fi
if [ "$(grep -c -- '--- PASS: TestSite' "$log")" -eq 0 ]; then
  echo "no site test ran" >&2
  exit 1
fi
# The all-at-once case is left out elsewhere because macOS refuses most of its connections, so it must pass here.
if [ "$(uname -s)" = Linux ] && ! grep -q -- '--- PASS: TestSiteManySlowConnections/all_at_once' "$log"; then
  echo "the all-at-once slow connection case did not pass" >&2
  exit 1
fi
