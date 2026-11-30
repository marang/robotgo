#!/usr/bin/env bash
set -euo pipefail

test "$(go env GOOS)" = darwin
fixture_dir=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/robotgo-macos-window.XXXXXXXX")
trap 'rm -rf -- "$fixture_dir"' EXIT
xcrun swiftc -module-cache-path "$fixture_dir/modules" \
  -o "$fixture_dir/robotgo-window-fixture" testdata/darwin_window_fixture.swift
export ROBOTGO_DARWIN_WINDOW_FIXTURE="$fixture_dir/robotgo-window-fixture"
export ROBOTGO_REQUIRE_DARWIN_WINDOW_INTEGRATION=1
failed=0
for cgo in 1 0; do
  printf 'macOS owned-window lifecycle with CGO_ENABLED=%s\n' "$cgo"
  build_env=(CGO_ENABLED="$cgo")
  if [[ $cgo == 1 ]]; then
    # The default Go cache cannot see C header changes outside the package directory.
    build_env+=(GOCACHE="$fixture_dir/go-cache")
  fi
  if output=$(env "${build_env[@]}" go test -tags darwinintegration \
      -run '^TestDarwinWindowRuntime$' -count=1 -timeout=60s -v . 2>&1); then
    scenarios=('' /owned-window-lifecycle /owned-input /cancellation-reaps-fixture)
    if [[ $cgo == 0 && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]; then
      scenarios+=(/owned-input/checked-move-click)
    fi
    for scenario in "${scenarios[@]}"; do
      test_name="TestDarwinWindowRuntime${scenario}"
      if ! grep -Eq "^[[:blank:]]*--- PASS: ${test_name} \\([0-9]+([.][0-9]+)?s\\)$" <<< "$output" ||
          grep -Eq "^[[:blank:]]*--- (SKIP|FAIL): ${test_name}([[:blank:]]|$)" <<< "$output"; then
        printf 'required test TestDarwinWindowRuntime%s did not pass\n' "$scenario" >&2
        failed=1
      fi
    done
  else
    failed=1
  fi
  printf '%s\n' "$output"
done
exit "$failed"
