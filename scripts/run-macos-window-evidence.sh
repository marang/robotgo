#!/usr/bin/env bash
set -euo pipefail

test "$(go env GOOS)" = darwin
fixture_dir=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/robotgo-macos-window.XXXXXXXX")
trap 'rm -rf -- "$fixture_dir"' EXIT
xcrun swiftc -module-cache-path "$fixture_dir/modules" \
  -o "$fixture_dir/robotgo-window-fixture" testdata/darwin_window_fixture.swift

make_app() {
  local role=$1
  local app="$fixture_dir/$role.app"
  mkdir -p "$app/Contents/MacOS"
  cp "$fixture_dir/robotgo-window-fixture" "$app/Contents/MacOS/robotgo-window-fixture"
  cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>robotgo-window-fixture</string>
  <key>CFBundleIdentifier</key><string>com.izoone.robotgo.test.$role</string>
  <key>CFBundleName</key><string>RobotGo Test $role</string>
  <key>CFBundlePackageType</key><string>APPL</string>
</dict>
</plist>
EOF
}

make_app window
make_app focus
export ROBOTGO_DARWIN_WINDOW_FIXTURE="$fixture_dir/window.app/Contents/MacOS/robotgo-window-fixture"
export ROBOTGO_DARWIN_FOCUS_FIXTURE="$fixture_dir/focus.app/Contents/MacOS/robotgo-window-fixture"
export ROBOTGO_REQUIRE_DARWIN_WINDOW_INTEGRATION=1

failed=0
for cgo in 1 0; do
  printf 'macOS owned-window lifecycle with CGO_ENABLED=%s\n' "$cgo"
  if output=$(CGO_ENABLED="$cgo" go test -tags darwinintegration \
      -run '^TestDarwinWindowRuntime$' -count=1 -timeout=60s -v . 2>&1); then
    if ! grep -q '^--- PASS: TestDarwinWindowRuntime ' <<< "$output"; then
      echo 'required owned-window lifecycle test did not pass' >&2
      failed=1
    fi
  else
    failed=1
  fi
  printf '%s\n' "$output"
done
exit "$failed"
