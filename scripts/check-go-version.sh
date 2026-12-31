#!/usr/bin/env bash
# Prints the Go version and fails unless it equals the go line of backend/go.mod.
# With an argument, checks that version instead (the image job passes the version printed inside the image).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
want="go$(awk '$1 == "go" { print $2; exit }' "$root/backend/go.mod")"
if [ "$want" = "go" ]; then
  echo "no go line in backend/go.mod" >&2
  exit 1
fi

if [ $# -eq 0 ]; then
  got="$(cd "$root/backend" && go env GOVERSION)"
else
  got="$1"
fi

echo "$got"
if [ "$got" != "$want" ]; then
  echo "Go version $got does not match backend/go.mod ($want)" >&2
  exit 1
fi
