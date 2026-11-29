#!/usr/bin/env bash
set -euo pipefail

test "$(go env GOOS)" = darwin
fixture_dir=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/robotgo-macos-capture.XXXXXXXX")
trap 'rm -rf -- "$fixture_dir"' EXIT
xcrun swiftc -module-cache-path "$fixture_dir/modules" \
  -o "$fixture_dir/robotgo-capture-fixture" testdata/darwin_capture_fixture.swift
export ROBOTGO_DARWIN_CAPTURE_FIXTURE="$fixture_dir/robotgo-capture-fixture"
export ROBOTGO_REQUIRE_DARWIN_CAPTURE_INTEGRATION=1

failed=0
for cgo in 1 0; do
  printf 'macOS synthetic capture with CGO_ENABLED=%s\n' "$cgo"
  if output=$(ROBOTGO_COVER_CGO="$cgo" CGO_ENABLED="$cgo" go test -tags darwinintegration \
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
