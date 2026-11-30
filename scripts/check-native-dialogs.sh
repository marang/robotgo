#!/usr/bin/env bash
# GUI qualification is restricted to disposable runners on the immutable CI ref.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ${GITHUB_REPOSITORY:-} == marang/robotgo ]]
[[ ${GITHUB_SHA:-} =~ ^[0-9a-f]{40}$ && ${GITHUB_REF:-} == "refs/heads/ci/entire/$GITHUB_SHA" ]]
[[ $(git rev-parse HEAD) == "$GITHUB_SHA" ]]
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
    require_cases . darwinintegration "$suite" 180s "$suite/Accept" "$suite/Reject" "$suite/CancelCleanup" "$suite/Abort"
    require_cases ./internal/darwinalert darwinintegration TestPureGoDarwinAlertOwnedNotificationCancel 30s
    ;;
  windows)
    export ROBOTGO_REQUIRE_WINDOWS_ALERT_INTEGRATION=1
    suite=TestPureGoWindowsAlertRuntime
    require_cases . windowsintegration "$suite" 90s "$suite/Accept" "$suite/Cancel" "$suite/TitlebarClose" "$suite/CancelCleanup"
    ;;
  *) echo 'native dialog qualification requires macOS or Windows' >&2; exit 1 ;;
esac
