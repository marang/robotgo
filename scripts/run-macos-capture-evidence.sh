#!/usr/bin/env bash
set -euo pipefail

test "$(go env GOOS)" = darwin
export ROBOTGO_REQUIRE_DARWIN_CAPTURE_INTEGRATION=1

failed=0
for cgo in 1 0; do
  printf 'macOS synthetic capture with CGO_ENABLED=%s\n' "$cgo"
  if output=$(CGO_ENABLED="$cgo" go test -tags darwinintegration \
      -run '^TestDarwinCaptureSyntheticWindow$' -count=1 -timeout=45s -v . 2>&1); then
    if ! grep -q '^--- PASS: TestDarwinCaptureSyntheticWindow ' <<< "$output"; then
      echo 'required synthetic capture test did not pass' >&2
      failed=1
    fi
  else
    failed=1
  fi
  printf '%s\n' "$output"
done
exit "$failed"
