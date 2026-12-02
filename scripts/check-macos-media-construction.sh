#!/usr/bin/env bash
# Construct and inspect synthetic events. This fixture does not post input.
set -euo pipefail
test "$(uname -s)" = Darwin
if ! events=$(CGO_ENABLED=0 ROBOTGO_REQUIRE_DARWIN_MEDIA_CONSTRUCTION=1 \
  go test -json -count=1 -timeout=45s -run '^TestDarwinMediaEventConstruction$' ./internal/darwininput); then
  printf '%s\n' "$events" >&2
  exit 1
fi
# go test also succeeds with no matching tests or with only a skip.
jq -es 'any(.[]; .Action == "pass" and .Test == "TestDarwinMediaEventConstruction/AppKitRoundTrip")' <<<"$events" >/dev/null
echo 'PASS: Pure-Go macOS media event AppKit round trip (no input posted)'
