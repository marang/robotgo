#!/usr/bin/env bash
# GUI qualification is restricted to disposable runners on the immutable CI ref.
set -euo pipefail

reject_native_dialog_run() {
  printf 'native dialog qualification rejected: %s\n' "$1" >&2
  exit 1
}

if [[ ${RUNNER_ENVIRONMENT:-} != github-hosted ]]; then
  reject_native_dialog_run 'runner is not GitHub-hosted'
fi
if [[ ${GITHUB_REPOSITORY:-} != marang/robotgo ]]; then
  reject_native_dialog_run 'repository identity mismatch'
fi
if [[ ! ${GITHUB_SHA:-} =~ ^[0-9a-f]{40}$ ]]; then
  reject_native_dialog_run 'invalid commit identity'
fi
if [[ ${GITHUB_REF:-} != "refs/heads/ci/entire/$GITHUB_SHA" ]]; then
  reject_native_dialog_run 'immutable ref mismatch'
fi
if ! actual_head=$(git rev-parse --verify HEAD 2>/dev/null); then
  reject_native_dialog_run 'cannot resolve checked-out commit'
fi
if [[ $actual_head != "$GITHUB_SHA" ]]; then
  reject_native_dialog_run 'checked-out commit mismatch'
fi
export CGO_ENABLED=0

require_cases() {
  local pkg=$1 tags=$2 suite=$3 timeout=$4 events name
  shift 4
  if ! events=$(go test -json -count=1 -timeout="$timeout" -tags "$tags" -run "^$suite$" "$pkg"); then
    printf '%s\n' "$events" >&2
    return 1
  fi
  for name in "$suite" "$@"; do
    if ! jq -es --arg name "$name" 'any(.[]; .Action == "pass" and .Test == $name)' <<<"$events" >/dev/null; then
      printf 'missing native dialog PASS: %s\n' "$name" >&2
      return 1
    fi
    printf 'PASS: %s\n' "$name"
  done
}

case "$(go env GOHOSTOS)" in
  darwin)
    export ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION=1
    suite=TestPureGoDarwinAlertIntegration
    require_cases . darwinintegration "$suite" 180s "$suite/SwiftNativeControl" \
      "$suite/Accept" "$suite/Reject" "$suite/CancelCleanup" "$suite/Abort"
    require_cases ./internal/darwinalert darwinintegration TestPureGoDarwinAlertOwnedNotificationCancel 30s
    ;;
  windows)
    export ROBOTGO_REQUIRE_WINDOWS_ALERT_INTEGRATION=1
    suite=TestPureGoWindowsAlertRuntime
    require_cases . windowsintegration "$suite" 90s "$suite/Accept" "$suite/Cancel" "$suite/TitlebarClose" "$suite/CancelCleanup"
    ;;
  *) echo 'native dialog qualification requires macOS or Windows' >&2; exit 1 ;;
esac
