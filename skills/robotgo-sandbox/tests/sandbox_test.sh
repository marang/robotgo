#!/usr/bin/env bash
# Hermetic test suite for skills/robotgo-sandbox/scripts/{robotgo-sandbox,robotgo-mcp-sandbox}.
# Uses only private temp directories and fake binaries (plus an optional read-only real-bwrap
# smoke test when bwrap and unprivileged user namespaces are available; zero host desktop
# or real $HOME access).

set -euo pipefail

SCRIPT_DIR="$(cd -P "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(cd -P "$SCRIPT_DIR/.." && pwd)"
SANDBOX_BIN="$SKILL_DIR/scripts/robotgo-sandbox"
MCP_WRAPPER_BIN="$SKILL_DIR/scripts/robotgo-mcp-sandbox"
POLICY_TEMPLATE="$SKILL_DIR/references/sandbox-policy.json"
HOST_PATH="$PATH"

TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/robotgo-sandbox-test.XXXXXX")"
chmod 0700 "$TEST_ROOT"

cleanup() {
  # Ensure any background fake sway processes started in tests are terminated.
  if [[ -f "$TEST_ROOT/runtime/robotgo-sandbox/sway.pid" ]]; then
    local pid=""
    IFS= read -r pid < "$TEST_ROOT/runtime/robotgo-sandbox/sway.pid" || true
    if [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null; then
      kill -TERM "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  fi
  rm -rf -- "$TEST_ROOT"
}
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM
trap cleanup EXIT

FAILURES=0
PASSES=0

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  FAILURES=$((FAILURES + 1))
}

pass() {
  printf 'PASS: %s\n' "$*"
  PASSES=$((PASSES + 1))
}

assert_eq() {
  local expected="$1"
  local actual="$2"
  local label="$3"
  if [[ "$expected" == "$actual" ]]; then
    pass "$label"
  else
    fail "$label (expected='$expected', actual='$actual')"
  fi
}

assert_contains() {
  local haystack="$1"
  local needle="$2"
  local label="$3"
  if [[ "$haystack" == *"$needle"* ]]; then
    pass "$label"
  else
    fail "$label (missing '$needle')"
  fi
}

assert_not_contains() {
  local haystack="$1"
  local needle="$2"
  local label="$3"
  if [[ "$haystack" != *"$needle"* ]]; then
    pass "$label"
  else
    fail "$label (unexpectedly contained '$needle')"
  fi
}

assert_not_line_prefix() {
  local haystack="$1"
  local prefix="$2"
  local label="$3"
  if printf '%s\n' "$haystack" | grep -q "^${prefix}"; then
    fail "$label (unexpectedly matched line starting with '$prefix')"
  else
    pass "$label"
  fi
}

# --- 1. Syntax & permission checks ---
bash -n "$SANDBOX_BIN" && pass "bash -n robotgo-sandbox" || fail "bash -n robotgo-sandbox"
bash -n "$MCP_WRAPPER_BIN" && pass "bash -n robotgo-mcp-sandbox" || fail "bash -n robotgo-mcp-sandbox"
bash -n "$SCRIPT_DIR/sandbox_test.sh" && pass "bash -n sandbox_test.sh" || fail "bash -n sandbox_test.sh"

# --- Prepare isolated fake environment ---
FAKE_BIN="$TEST_ROOT/fake-bin"
FAKE_HOME="$TEST_ROOT/home"
FAKE_RUNTIME="$TEST_ROOT/runtime"
FAKE_LOG="$TEST_ROOT/logs"
FAKE_TMP="$TEST_ROOT/tmp"
FAKE_X11_DIR="$TEST_ROOT/x11-unix"
mkdir -p "$FAKE_BIN" "$FAKE_HOME/.ssh" "$FAKE_HOME/.mozilla" "$FAKE_HOME/.config/google-chrome" \
  "$FAKE_HOME/.var/app" "$FAKE_HOME/.local/share/keyrings" \
  "$FAKE_HOME/projects/app" "$FAKE_HOME/readonly-data" "$FAKE_TMP/allowed-subdir" \
  "$FAKE_RUNTIME/pulse" "$FAKE_LOG" "$FAKE_X11_DIR"
chmod 0700 "$FAKE_RUNTIME" "$FAKE_HOME" "$FAKE_TMP" "$FAKE_X11_DIR"

# Create a fake host SWAYSOCK, PipeWire socket, PulseAudio socket, and host X11 socket (:99).
python3 - "$FAKE_RUNTIME/host-sway.sock" "$FAKE_RUNTIME/pipewire-0" "$FAKE_RUNTIME/pulse/native" "$FAKE_X11_DIR/X99" <<'PY'
import socket, sys
for path in sys.argv[1:]:
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.bind(path)
    s.close()
PY

# Fake sway: records env, config, and spawn count; creates real Unix domain sockets
# inside XDG_RUNTIME_DIR, writes sway.ready atomically, and sleeps until terminated.
cat > "$FAKE_BIN/sway" <<EOF
#!/usr/bin/env bash
set -euo pipefail
log_dir="$FAKE_LOG"
printf '%s\n' "\$\$" >> "\$log_dir/sway.spawns"
env | sort > "\$log_dir/sway.env"
cfg=""
while (( \$# > 0 )); do
  case "\$1" in
    -c|--config) shift; cfg="\$1" ;;
  esac
  shift
done
cp "\$cfg" "\$log_dir/sway.conf.copy"

if [[ -f "\$log_dir/sway.delay" ]]; then
  sleep 0.3
fi

wayland_sock="\$XDG_RUNTIME_DIR/wayland-1"
sway_sock="\$XDG_RUNTIME_DIR/sway-ipc.\$\$.sock"
python3 - "\$wayland_sock" "\$sway_sock" <<'PY'
import socket, sys
for p in sys.argv[1:]:
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.bind(p)
    s.close()
PY

ready="\$XDG_RUNTIME_DIR/sway.ready"
if grep -q '^xwayland enable\$' "\$cfg"; then
  fake_disp=":77"
  if [[ -f "\$log_dir/fake_xwayland_display" ]]; then
    IFS= read -r fake_disp < "\$log_dir/fake_xwayland_display" || true
  fi
  x11_dir="$FAKE_X11_DIR"
  if [[ "\$fake_disp" =~ ^:([0-9]+)\$ ]]; then
    x11_sock="\$x11_dir/X\${BASH_REMATCH[1]}"
    if [[ ! -S "\$x11_sock" ]]; then
      python3 - "\$x11_sock" <<'PY'
import socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.bind(sys.argv[1])
s.close()
PY
    fi
  fi
  printf '%s\n%s\n%s\n' "wayland-1" "\$sway_sock" "\$fake_disp" > "\$ready.tmp"
else
  printf '%s\n%s\n' "wayland-1" "\$sway_sock" > "\$ready.tmp"
fi
mv -f "\$ready.tmp" "\$ready"

trap 'exit 0' TERM INT
while true; do
  sleep 0.2
done
EOF

# Fake swaymsg: distinguishes host SWAYSOCK vs sandbox sway.sock.
cat > "$FAKE_BIN/swaymsg" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
sock=""
args=()
while (( $# > 0 )); do
  case "$1" in
    -s) shift; sock="$1" ;;
    *) args+=("$1") ;;
  esac
  shift
done
printf 'sock=%s args=%s\n' "$sock" "${args[*]}" >> "$log_dir/swaymsg.log"

if [[ "${args[0]:-}" == "-t" && "${args[1]:-}" == "get_outputs" ]]; then
  if [[ "$sock" == *"host-sway.sock" ]]; then
    if [[ "${FAKE_HOST_OUT_OF_RANGE:-0}" == "1" ]]; then
      printf '[{"name":"DP-1","active":true,"focused":true,"scale":1.0,"rect":{"width":99999,"height":99999}}]\n'
      exit 0
    fi
    cat <<'JSON'
[
  {"name":"DP-1","active":true,"focused":false,"scale":1.0,"rect":{"width":1920,"height":1080}},
  {"name":"DP-2","active":true,"focused":true,"scale":1.5,"rect":{"width":2560,"height":1440}}
]
JSON
    exit 0
  fi
  mode_file="$log_dir/sandbox.mode"
  w=2560; h=1440
  if [[ -f "$mode_file" ]]; then
    IFS=x read -r w h < "$mode_file"
  fi
  printf '[{"name":"HEADLESS-1","active":true,"focused":true,"scale":1.0,"rect":{"width":%s,"height":%s}}]\n' "$w" "$h"
  exit 0
fi

if [[ "${args[*]}" == *"output HEADLESS-1 mode "* ]]; then
  for tok in "${args[@]}"; do
    if [[ "$tok" =~ ^([0-9]+)x([0-9]+)@ ]]; then
      printf '%sx%s\n' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" > "$log_dir/sandbox.mode"
    fi
  done
  exit 0
fi

if [[ "${args[0]:-}" == "exit" ]]; then
  pid_file="$(dirname "$sock")/sway.pid"
  if [[ -f "$pid_file" ]]; then
    IFS= read -r p < "$pid_file"
    kill -TERM "$p" 2>/dev/null || true
  fi
  exit 0
fi
EOF

# Fake bwrap: records arguments and verifies ephemeral/profile paths exist during execution.
cat > "$FAKE_BIN/bwrap" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
printf '%s\n' "$@" > "$log_dir/bwrap.args"
prev=""
for a in "$@"; do
  if [[ "$a" == "/home/sandbox" && -n "$prev" ]]; then
    printf '%s\n' "$prev" > "$log_dir/bwrap.profile_home"
  fi
  prev="$a"
done
if [[ "${FAKE_BWRAP_FAIL:-0}" == "1" ]]; then
  exit 42
fi
exit 0
EOF

# Fake flatpak: records env and args (runs under env -i, so embed log_dir).
cat > "$FAKE_BIN/flatpak" <<EOF
#!/usr/bin/env bash
set -euo pipefail
log_dir="$FAKE_LOG"
env | sort > "\$log_dir/flatpak.env"
printf '%s\n' "\$@" > "\$log_dir/flatpak.args"
exit 0
EOF

# Fake wf-recorder: records env and args, writes dummy byte to -f FIFO (or exits early on FAKE_WF_FAIL / FAKE_WF_EXIT0).
cat > "$FAKE_BIN/wf-recorder" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
env | sort > "$log_dir/wf-recorder.env"
printf '%s\n' "$@" > "$log_dir/wf-recorder.args"
if [[ "${FAKE_WF_FAIL:-0}" == "1" ]]; then
  printf 'simulated wf-recorder failure\n' >&2
  exit 7
fi
if [[ "${FAKE_WF_EXIT0:-0}" == "1" ]]; then
  exit 0
fi
fifo=""
while (( $# > 0 )); do
  if [[ "$1" == "-f" ]]; then
    shift
    fifo="$1"
  fi
  shift
done
if [[ -n "$fifo" ]]; then
  printf 'FAKE_MKV' > "$fifo" || true
fi
sleep 5 || true
EOF

# Fake mpv: records env and args, drains FIFO, then exits cleanly (or with FAKE_MPV_EXIT).
cat > "$FAKE_BIN/mpv" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
env | sort > "$log_dir/mpv.env"
printf '%s\n' "$@" > "$log_dir/mpv.args"
last="${@: -1}"
if [[ -p "$last" ]]; then
  cat "$last" >/dev/null || true
fi
exit "${FAKE_MPV_EXIT:-0}"
EOF

# Fake wayvnc: records env and args.
cat > "$FAKE_BIN/wayvnc" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
env | sort > "$log_dir/wayvnc.env"
printf '%s\n' "$@" > "$log_dir/wayvnc.args"
exit 0
EOF

# Fake robotgo-mcp: records env, args, and any piped stdin; emits one clean MCP stdout marker.
cat > "$FAKE_BIN/robotgo-mcp" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
log_dir="${TEST_LOG_DIR:?}"
env | sort > "$log_dir/mcp.env"
printf '%s\n' "$@" > "$log_dir/mcp.args"
if [[ ! -t 0 ]]; then
  cat > "$log_dir/mcp.stdin" || true
fi
printf '{"jsonrpc":"2.0","id":1,"result":{"ok":true}}\n'
EOF

# Fake go (only used when testing --build-mcp relative --output).
FAKE_GO_BIN="$TEST_ROOT/fake-go-bin"
mkdir -p "$FAKE_GO_BIN"
cat > "$FAKE_GO_BIN/go" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
out=""
while (( $# > 0 )); do
  if [[ "$1" == "-o" ]]; then
    shift
    out="$1"
  fi
  shift
done
[[ -n "$out" ]] || exit 1
printf '#!/usr/bin/env bash\necho fake-built\n' > "$out"
EOF
chmod 0755 "$FAKE_BIN"/* "$FAKE_GO_BIN"/*

run_env() {
  env \
    PATH="$FAKE_BIN:$HOST_PATH" \
    HOME="$FAKE_HOME" \
    TMPDIR="$FAKE_TMP" \
    XDG_RUNTIME_DIR="$FAKE_RUNTIME" \
    XDG_DATA_HOME="$FAKE_HOME/.local/share" \
    XDG_CONFIG_HOME="$FAKE_HOME/.config" \
    DISPLAY=":99" \
    WAYLAND_DISPLAY="wayland-host-secret" \
    WAYLAND_SOCKET="99" \
    SWAYSOCK="$FAKE_RUNTIME/host-sway.sock" \
    I3SOCK="/tmp/fake-i3.sock" \
    HYPRLAND_INSTANCE_SIGNATURE="fake-hypr" \
    XAUTHORITY="$FAKE_HOME/.Xauthority" \
    DBUS_SESSION_BUS_ADDRESS="unix:path=/tmp/fake-host-dbus" \
    AT_SPI_BUS_ADDRESS="unix:path=/tmp/fake-host-atspi" \
    ROBOTGO_FORCE_PORTAL="1" \
    ROBOTGO_WAYLAND_BACKEND="portal" \
    XDG_SESSION_DESKTOP="gnome" \
    XDG_CURRENT_DESKTOP="GNOME" \
    ROBOTGO_SANDBOX_X11_SOCKET_DIR="$FAKE_X11_DIR" \
    TEST_LOG_DIR="$FAKE_LOG" \
    "$@"
}

# --- 2. Sandbox lifecycle: status (stopped) -> concurrent start -> resize -> stop ---
if run_env "$SANDBOX_BIN" status >/dev/null 2>&1; then
  fail "status before start should exit non-zero"
else
  pass "status reports stopped before start"
fi

# Unknown start option must fail closed.
if run_env "$SANDBOX_BIN" start --bogus-flag >/dev/null 2>&1; then
  fail "start --bogus-flag should be rejected"
else
  pass "start rejects unknown flag"
fi

# Concurrent start calls must serialize via flock and spawn exactly one Sway process.
: > "$FAKE_LOG/sway.spawns"
: > "$FAKE_LOG/sway.delay"
run_env "$SANDBOX_BIN" start >/dev/null 2>&1 &
p_start_1=$!
run_env "$SANDBOX_BIN" start >/dev/null 2>&1 &
p_start_2=$!
wait "$p_start_1" && pass "concurrent start #1 succeeded" || fail "concurrent start #1 failed"
wait "$p_start_2" && pass "concurrent start #2 succeeded" || fail "concurrent start #2 failed"
rm -f "$FAKE_LOG/sway.delay"

spawn_count="$(wc -l < "$FAKE_LOG/sway.spawns")"
assert_eq "1" "$spawn_count" "concurrent start calls spawn exactly one headless Sway instance"

# Background sway must NOT hold .lifecycle.lock after start finishes.
if flock -n "$FAKE_RUNTIME/robotgo-sandbox/.lifecycle.lock" true; then
  pass "lifecycle lock released cleanly (not inherited by sway)"
else
  fail "lifecycle lock remained held after start returned"
fi

rt_mode="$(stat -c '%a' "$FAKE_RUNTIME/robotgo-sandbox")"
assert_eq "700" "$rt_mode" "runtime dir has mode 0700"

sway_conf="$(cat "$FAKE_LOG/sway.conf.copy")"
assert_contains "$sway_conf" "output HEADLESS-1 mode 2560x1440@60Hz scale 1" "start picks focused host logical size 2560x1440 at scale 1"
assert_contains "$sway_conf" "xwayland disable" "xwayland disabled by default"
assert_contains "$sway_conf" '$XDG_RUNTIME_DIR/sway.ready' "sway.conf uses \$XDG_RUNTIME_DIR/sway.ready without path interpolation"

sway_env="$(cat "$FAKE_LOG/sway.env")"
assert_contains "$sway_env" "WLR_BACKENDS=headless" "sway launched with WLR_BACKENDS=headless"
assert_contains "$sway_env" "XDG_RUNTIME_DIR=$FAKE_RUNTIME/robotgo-sandbox" "sway pinned to private runtime dir"
assert_contains "$sway_env" "HOME=$FAKE_RUNTIME/robotgo-sandbox/sway-home" "sway uses private empty sway-home"
assert_not_contains "$sway_env" "WAYLAND_DISPLAY=wayland-host-secret" "host WAYLAND_DISPLAY stripped from sway"
assert_not_contains "$sway_env" "WAYLAND_SOCKET=" "host WAYLAND_SOCKET stripped from sway"
assert_not_contains "$sway_env" "DISPLAY=:99" "host DISPLAY stripped from sway"
assert_not_contains "$sway_env" "SWAYSOCK=" "host SWAYSOCK stripped from sway"

status_out="$(run_env "$SANDBOX_BIN" status)"
assert_contains "$status_out" "status=running" "status reports running"
assert_contains "$status_out" "wayland_display=wayland-sandbox" "status exposes deterministic wayland-sandbox socket"
assert_contains "$status_out" "HEADLESS-1 2560x1440 scale=1" "status reports HEADLESS-1 geometry"
assert_contains "$status_out" "xwayland=disabled" "status reports xwayland=disabled by default"

# Starting with --xwayland while already running without XWayland must fail closed.
if run_env "$SANDBOX_BIN" start --xwayland >/dev/null 2>&1; then
  fail "start --xwayland should fail when sandbox is already running without XWayland"
else
  pass "start --xwayland rejects mismatch when sandbox runs without XWayland"
fi

run_env "$SANDBOX_BIN" resize 1920x1080
status_after_resize="$(run_env "$SANDBOX_BIN" status)"
assert_contains "$status_after_resize" "HEADLESS-1 1920x1080 scale=1" "resize updates HEADLESS-1 to 1920x1080"

for bad_mode in "10x10" "0800x0600" "1920x1080@0"; do
  if run_env "$SANDBOX_BIN" resize "$bad_mode" >/dev/null 2>&1; then
    fail "invalid resize mode '$bad_mode' should fail"
  else
    pass "invalid resize mode '$bad_mode' rejected"
  fi
done

# --- 3. bwrap isolation, opt-in --audio, ephemeral cleanup, profiles, and mount guardrails ---
# Default run is muted (no pipewire-0).
run_env "$SANDBOX_BIN" run --ephemeral -- echo hello
bwrap_args="$(cat "$FAKE_LOG/bwrap.args")"
eph_home="$(cat "$FAKE_LOG/bwrap.profile_home")"
assert_contains "$bwrap_args" "--clearenv" "bwrap clears inherited host environment"
assert_contains "$bwrap_args" "/home/sandbox" "bwrap mounts synthetic /home/sandbox"
assert_contains "$bwrap_args" "/run/sandbox/wayland-sandbox" "bwrap binds sandbox Wayland socket"
assert_not_contains "$bwrap_args" "pipewire-0" "default run omits PipeWire socket (muted by default)"
if [[ -e "$eph_home" ]]; then
  fail "ephemeral profile directory was not cleaned up: $eph_home"
else
  pass "ephemeral profile directory removed after exit"
fi

# --mute remains accepted as backwards-compatible no-op; --audio + --mute rejected.
run_env "$SANDBOX_BIN" run --ephemeral --mute -- echo hello
pass "--mute accepted as backwards-compatible no-op"
if run_env "$SANDBOX_BIN" run --ephemeral --audio --mute -- echo hello >/dev/null 2>&1; then
  fail "combining --audio and --mute should fail"
else
  pass "combining --audio and --mute rejected"
fi

# Ephemeral cleanup on non-zero child exit.
if run_env env FAKE_BWRAP_FAIL=1 "$SANDBOX_BIN" run --ephemeral -- false; then
  fail "expected non-zero exit when child fails"
else
  eph_home_fail="$(cat "$FAKE_LOG/bwrap.profile_home")"
  if [[ -e "$eph_home_fail" ]]; then
    fail "ephemeral profile leaked on child failure: $eph_home_fail"
  else
    pass "ephemeral profile cleaned up even on non-zero exit"
  fi
fi

# Named profile with explicit share-dir, ro-dir (including narrow /tmp subdir), and opt-in --audio.
run_env "$SANDBOX_BIN" run --profile cad-work --audio --share-dir "$FAKE_HOME/projects/app" --ro-dir "$FAKE_TMP/allowed-subdir" -- blender
bwrap_args="$(cat "$FAKE_LOG/bwrap.args")"
assert_contains "$bwrap_args" "$FAKE_HOME/.local/share/robotgo-sandbox/profiles/cad-work" "named profile path created under XDG_DATA_HOME"
assert_contains "$bwrap_args" "$FAKE_HOME/projects/app" "explicit --share-dir mounted"
assert_contains "$bwrap_args" "$FAKE_TMP/allowed-subdir" "narrow subdirectory under /tmp is allowed"
assert_contains "$bwrap_args" "/run/sandbox/pipewire-0" "PipeWire socket bound when --audio is explicitly passed"

# Guardrail checks: real $HOME, ancestor dirs, runtime dirs, /tmp, system executable trees.
for forbidden in \
  "$FAKE_HOME" \
  "$FAKE_HOME/.config" \
  "$FAKE_HOME/.var" \
  "$FAKE_HOME/.local/share" \
  "$FAKE_HOME/.ssh" \
  "$FAKE_HOME/.mozilla" \
  "$FAKE_HOME/.config/google-chrome" \
  "$FAKE_RUNTIME" \
  "$FAKE_RUNTIME/robotgo-sandbox" \
  "/tmp" \
  "/tmp/.X11-unix" \
  "/var/tmp" \
  "/usr" \
  "/usr/bin" \
  "/bin" \
  "/lib" \
  "/etc" \
  "/etc/ssl" \
  "/run"; do
  if [[ -d "$forbidden" ]]; then
    if run_env "$SANDBOX_BIN" run --share-dir "$forbidden" -- true >/dev/null 2>&1; then
      fail "should refuse mounting forbidden path: $forbidden"
    else
      pass "refuses mounting forbidden path: $forbidden"
    fi
  fi
done

if run_env "$SANDBOX_BIN" run --profile "../escape" -- true >/dev/null 2>&1; then
  fail "should reject path-traversal profile name"
else
  pass "rejects path-traversal profile name"
fi

# --- 3b. Real bwrap end-to-end smoke test (systemd-resolved /etc/resolv.conf + /home/sandbox) ---
REAL_BWRAP="$(PATH="$HOST_PATH" command -v bwrap 2>/dev/null || true)"
if [[ -n "$REAL_BWRAP" ]] && "$REAL_BWRAP" --ro-bind /usr /usr --ro-bind /etc /etc --symlink usr/bin /bin --symlink usr/lib /lib --symlink usr/lib64 /lib64 --proc /proc --dev /dev -- /bin/true >/dev/null 2>&1; then
  REAL_BWRAP_BIN_DIR="$TEST_ROOT/real-bwrap-bin"
  mkdir -p "$REAL_BWRAP_BIN_DIR"
  ln -s "$REAL_BWRAP" "$REAL_BWRAP_BIN_DIR/bwrap"
  # Copy fake swaymsg/sway only so is_sandbox_running succeeds while bwrap itself is 100% real.
  ln -s "$FAKE_BIN/swaymsg" "$REAL_BWRAP_BIN_DIR/swaymsg"
  ln -s "$FAKE_BIN/sway" "$REAL_BWRAP_BIN_DIR/sway"

  real_bwrap_out="$(
    env \
      PATH="$REAL_BWRAP_BIN_DIR:$HOST_PATH" \
      HOME="$FAKE_HOME" \
      TMPDIR="$FAKE_TMP" \
      XDG_RUNTIME_DIR="$FAKE_RUNTIME" \
      XDG_DATA_HOME="$FAKE_HOME/.local/share" \
      XDG_CONFIG_HOME="$FAKE_HOME/.config" \
      TEST_LOG_DIR="$FAKE_LOG" \
      "$SANDBOX_BIN" run --ephemeral -- /usr/bin/sh -c '
        set -eu
        test "$HOME" = "/home/sandbox"
        test -d /home/sandbox/.config
        test -S /run/sandbox/wayland-sandbox
        test -r /etc/resolv.conf
        test ! -e "$1"
        printf "REAL_BWRAP_OK\n"
      ' _ "$FAKE_HOME"
  )"
  assert_eq "REAL_BWRAP_OK" "$real_bwrap_out" "real bwrap smoke test succeeds with /etc/resolv.conf and isolated /home/sandbox"
else
  printf 'SKIP: real bwrap smoke test (bwrap or unprivileged user namespaces unavailable)\n'
fi

# --- 4. Flatpak fallback path, hardening flags, and option-injection defense ---
# Default Flatpak run is muted and hardened, with '--' before the app ref.
run_env "$SANDBOX_BIN" run --profile fp-app --flatpak --share-dir "$FAKE_HOME/projects/app" -- org.example.App --user-arg
fp_args="$(cat "$FAKE_LOG/flatpak.args")"
fp_env="$(cat "$FAKE_LOG/flatpak.env")"
for expected_fp_flag in \
  "--die-with-parent" \
  "--nofilesystem=home" \
  "--nofilesystem=host" \
  "--nofilesystem=host-os" \
  "--nofilesystem=host-etc" \
  "--nosocket=x11" \
  "--nosocket=fallback-x11" \
  "--nosocket=system-bus" \
  "--nosocket=ssh-auth" \
  "--nosocket=gpg-agent" \
  "--nosocket=pcsc" \
  "--nosocket=cups" \
  "--no-session-bus" \
  "--no-a11y-bus" \
  "--no-documents-portal" \
  "--socket=wayland" \
  "--unset-env=FLATPAK_USER_DIR" \
  "--unset-env=XAUTHORITY" \
  "--nosocket=pulseaudio" \
  "--nofilesystem=xdg-run/pipewire-0"; do
  assert_contains "$fp_args" "$expected_fp_flag" "flatpak includes hardening flag $expected_fp_flag"
done
assert_contains "$fp_args" $'--\norg.example.App\n--user-arg' "flatpak terminates options with -- before app ref and args"
assert_not_contains "$fp_args" "--env=WAYLAND_DISPLAY=" "flatpak does not override inner security-context WAYLAND_DISPLAY"
assert_contains "$fp_env" "WAYLAND_DISPLAY=wayland-sandbox" "outer flatpak pinned to wayland-sandbox"
assert_not_contains "$fp_env" "DISPLAY=:99" "flatpak strips host DISPLAY"
assert_not_line_prefix "$fp_env" "DBUS_SESSION_BUS_ADDRESS=" "default flatpak strips host DBUS_SESSION_BUS_ADDRESS"

# Flatpak with opt-in --audio forwards host PulseAudio and PipeWire sockets explicitly.
run_env "$SANDBOX_BIN" run --profile fp-app --flatpak --audio -- org.example.App
fp_audio_args="$(cat "$FAKE_LOG/flatpak.args")"
fp_audio_env="$(cat "$FAKE_LOG/flatpak.env")"
assert_not_contains "$fp_audio_args" "--nosocket=pulseaudio" "flatpak --audio omits --nosocket=pulseaudio"
assert_contains "$fp_audio_args" "--socket=pulseaudio" "flatpak --audio enables --socket=pulseaudio when host pulse socket exists"
assert_contains "$fp_audio_env" "PULSE_SERVER=unix:$FAKE_RUNTIME/pulse/native" "flatpak --audio sets PULSE_SERVER to host pulse socket"
assert_contains "$fp_audio_args" "--filesystem=$FAKE_RUNTIME/pipewire-0" "flatpak --audio binds host pipewire-0 socket"
assert_contains "$fp_audio_args" "--env=PIPEWIRE_REMOTE=$FAKE_RUNTIME/pipewire-0" "flatpak --audio sets PIPEWIRE_REMOTE to host pipewire-0 socket"

# Flatpak with opt-in --flatpak-portal enables org.freedesktop.portal.Flatpak while
# retaining --sandbox isolation; non-Flatpak runs must reject --flatpak-portal.
if run_env "$SANDBOX_BIN" run --ephemeral --flatpak-portal -- /bin/true >/dev/null 2>&1; then
  fail "--flatpak-portal without --flatpak should be rejected"
else
  pass "--flatpak-portal rejected for non-Flatpak run"
fi
run_env "$SANDBOX_BIN" run --profile fp-app --flatpak --flatpak-portal -- org.example.App
fp_portal_args="$(cat "$FAKE_LOG/flatpak.args")"
fp_portal_env="$(cat "$FAKE_LOG/flatpak.env")"
assert_not_contains "$fp_portal_args" "--no-session-bus" "flatpak --flatpak-portal omits --no-session-bus"
assert_contains "$fp_portal_args" "--sandbox" "flatpak --flatpak-portal includes --sandbox"
assert_contains "$fp_portal_args" "--session-bus" "flatpak --flatpak-portal includes --session-bus"
assert_contains "$fp_portal_args" "--talk-name=org.freedesktop.portal.Flatpak" "flatpak --flatpak-portal talks to org.freedesktop.portal.Flatpak"
assert_contains "$fp_portal_args" "--no-documents-portal" "flatpak --flatpak-portal keeps --no-documents-portal"
assert_contains "$fp_portal_args" "--no-a11y-bus" "flatpak --flatpak-portal keeps --no-a11y-bus"
assert_contains "$fp_portal_env" "DBUS_SESSION_BUS_ADDRESS=unix:path=/tmp/fake-host-dbus" "flatpak --flatpak-portal forwards outer DBUS_SESSION_BUS_ADDRESS for xdg-dbus-proxy"

# Flatpak --flatpak-portal combined with --audio and implicit 'flatpak run' form.
run_env "$SANDBOX_BIN" run --profile fp-app --flatpak-portal --audio -- flatpak run org.example.App
fp_portal_audio_args="$(cat "$FAKE_LOG/flatpak.args")"
assert_contains "$fp_portal_audio_args" "--sandbox" "flatpak-portal + audio keeps --sandbox"
assert_contains "$fp_portal_audio_args" "--talk-name=org.freedesktop.portal.Flatpak" "flatpak-portal + audio talks to Flatpak portal"
assert_contains "$fp_portal_audio_args" "--socket=pulseaudio" "flatpak-portal + audio forwards PulseAudio"
assert_contains "$fp_portal_audio_args" "--env=PIPEWIRE_REMOTE=$FAKE_RUNTIME/pipewire-0" "flatpak-portal + audio forwards PipeWire"

# Flatpak --flatpak-portal fails closed when no session D-Bus is available.
if run_env env -u DBUS_SESSION_BUS_ADDRESS "$SANDBOX_BIN" run --ephemeral --flatpak --flatpak-portal -- org.example.App >/dev/null 2>&1; then
  fail "--flatpak-portal without DBUS_SESSION_BUS_ADDRESS or XDG_RUNTIME_DIR/bus should fail"
else
  pass "--flatpak-portal fails closed when no session D-Bus is available"
fi

# Flatpak option-injection negative tests.
for bad_fp_cmd in \
  "--filesystem=home" \
  "--socket=x11" \
  "-v" \
  "../org.example.App" \
  "org.example.App/x86_64/stable/extra"; do
  if run_env "$SANDBOX_BIN" run --ephemeral --flatpak -- "$bad_fp_cmd" org.example.App >/dev/null 2>&1; then
    fail "flatpak should reject injected/invalid app ref: $bad_fp_cmd"
  else
    pass "flatpak rejects injected/invalid app ref: $bad_fp_cmd"
  fi
done
if run_env "$SANDBOX_BIN" run --ephemeral -- flatpak run --filesystem=home org.example.App >/dev/null 2>&1; then
  fail "flatpak run form should reject injected --filesystem=home"
else
  pass "flatpak run form rejects injected --filesystem=home"
fi

# --- 5. Read-only viewer (wf-recorder -> mpv) + error cleanup + pluggable wayvnc ---
run_env "$SANDBOX_BIN" view
wf_env="$(cat "$FAKE_LOG/wf-recorder.env")"
wf_args="$(cat "$FAKE_LOG/wf-recorder.args")"
mpv_env="$(cat "$FAKE_LOG/mpv.env")"
mpv_args="$(cat "$FAKE_LOG/mpv.args")"
assert_contains "$wf_env" "WAYLAND_DISPLAY=wayland-sandbox" "wf-recorder captures from sandbox socket"
assert_contains "$wf_env" "XDG_RUNTIME_DIR=$FAKE_RUNTIME/robotgo-sandbox" "wf-recorder uses sandbox runtime dir"
assert_not_line_prefix "$wf_env" "DISPLAY=" "wf-recorder strips host DISPLAY"
assert_not_line_prefix "$wf_env" "WAYLAND_SOCKET=" "wf-recorder strips host WAYLAND_SOCKET"
assert_contains "$wf_args" "HEADLESS-1" "wf-recorder targets HEADLESS-1"
assert_contains "$mpv_env" "WAYLAND_DISPLAY=wayland-host-secret" "mpv renders on host compositor"
assert_contains "$mpv_args" "--no-audio" "mpv viewer is read-only/no-audio"
if compgen -G "$FAKE_RUNTIME/robotgo-sandbox/viewer.*" >/dev/null; then
  fail "viewer FIFO temp directory leaked after view exited"
else
  pass "viewer FIFO temp directory cleaned up after view exited"
fi

# Viewer cleanup when mpv exits non-zero.
if run_env env FAKE_MPV_EXIT=5 "$SANDBOX_BIN" view >/dev/null 2>&1; then
  fail "view should propagate non-zero mpv exit"
else
  if compgen -G "$FAKE_RUNTIME/robotgo-sandbox/viewer.*" >/dev/null; then
    fail "viewer FIFO leaked on non-zero mpv exit"
  else
    pass "viewer FIFO cleaned up on non-zero mpv exit"
  fi
fi

# Viewer does not deadlock when wf-recorder exits early with non-zero OR zero exit status.
if run_env env FAKE_WF_FAIL=1 "$SANDBOX_BIN" view >/dev/null 2>&1; then
  fail "view should fail when wf-recorder crashes early"
else
  if compgen -G "$FAKE_RUNTIME/robotgo-sandbox/viewer.*" >/dev/null; then
    fail "viewer FIFO leaked after early wf-recorder crash"
  else
    pass "view exits cleanly without deadlock when wf-recorder crashes early"
  fi
fi

if run_env env FAKE_WF_EXIT0=1 "$SANDBOX_BIN" view >/dev/null 2>&1; then
  fail "view should exit non-zero when wf-recorder exits 0 early before mpv"
else
  pass "view returns non-zero when wf-recorder exits 0 early"
fi

# Reject invalid FPS and leading-zero wayvnc port.
if run_env env ROBOTGO_SANDBOX_VIEW_FPS=0 "$SANDBOX_BIN" view >/dev/null 2>&1; then
  fail "should reject ROBOTGO_SANDBOX_VIEW_FPS=0"
else
  pass "rejects invalid ROBOTGO_SANDBOX_VIEW_FPS=0"
fi

if run_env env ROBOTGO_SANDBOX_WAYVNC_PORT=05910 "$SANDBOX_BIN" view --backend wayvnc >/dev/null 2>&1; then
  fail "should reject leading-zero wayvnc port 05910"
else
  pass "rejects leading-zero wayvnc port 05910"
fi

run_env "$SANDBOX_BIN" view --backend wayvnc >/dev/null 2>&1
wayvnc_args="$(cat "$FAKE_LOG/wayvnc.args")"
wayvnc_env="$(cat "$FAKE_LOG/wayvnc.env")"
assert_contains "$wayvnc_args" "127.0.0.1" "wayvnc binds strictly to loopback 127.0.0.1"
assert_contains "$wayvnc_env" "WAYLAND_DISPLAY=wayland-sandbox" "wayvnc targets sandbox Wayland socket"
assert_not_line_prefix "$wayvnc_env" "WAYLAND_SOCKET=" "wayvnc strips host WAYLAND_SOCKET"

# --- 6. Stop preserves named profiles, cleans runtime sockets, and protects unrelated recycled PIDs ---
run_env "$SANDBOX_BIN" stop
if run_env "$SANDBOX_BIN" status >/dev/null 2>&1; then
  fail "status should be stopped after stop"
else
  pass "stop terminates sandbox cleanly"
fi
if [[ -d "$FAKE_HOME/.local/share/robotgo-sandbox/profiles/cad-work" ]]; then
  pass "stop preserves persistent named profiles"
else
  fail "stop removed persistent named profile"
fi

# Out-of-range host logical resolution falls back cleanly to DEFAULT_MODE (1920x1080@60).
run_env env FAKE_HOST_OUT_OF_RANGE=1 "$SANDBOX_BIN" start
sway_conf_fallback="$(cat "$FAKE_LOG/sway.conf.copy")"
assert_contains "$sway_conf_fallback" "output HEADLESS-1 mode 1920x1080@60Hz scale 1" "out-of-range host output falls back to 1920x1080@60"
run_env "$SANDBOX_BIN" stop

# Recycled/unrelated PID in stale sway.pid must NOT be signaled by stop.
sleep 30 &
unrelated_pid=$!
printf '%s\n' "$unrelated_pid" > "$FAKE_RUNTIME/robotgo-sandbox/sway.pid"
run_env "$SANDBOX_BIN" stop >/dev/null 2>&1
if kill -0 "$unrelated_pid" 2>/dev/null; then
  pass "stop refuses to signal unrelated recycled PID"
  kill -TERM "$unrelated_pid" 2>/dev/null || true
  wait "$unrelated_pid" 2>/dev/null || true
else
  fail "stop signaled an unrelated process!"
fi

# --- 7. Fail-closed MCP wrapper (robotgo-mcp-sandbox) ---
POLICY_FILE="$FAKE_HOME/.config/robotgo-sandbox/policy.json"

# Must fail closed when policy is missing.
if run_env "$MCP_WRAPPER_BIN" >/dev/null 2>&1; then
  fail "robotgo-mcp-sandbox should fail closed when policy is missing"
else
  pass "robotgo-mcp-sandbox fails closed when policy is missing"
fi

# Init in a pre-existing shared dir must NOT chmod the pre-existing parent directory.
SHARED_PARENT="$TEST_ROOT/shared-parent"
mkdir -p "$SHARED_PARENT"
chmod 0755 "$SHARED_PARENT"
run_env "$MCP_WRAPPER_BIN" --init-policy --policy "$SHARED_PARENT/custom-policy.json"
assert_eq "755" "$(stat -c '%a' "$SHARED_PARENT")" "--init-policy preserves permissions of pre-existing parent directory"

# Init default policy in a newly created private config dir.
run_env "$MCP_WRAPPER_BIN" --init-policy --policy "$POLICY_FILE"
policy_mode="$(stat -c '%a' "$POLICY_FILE")"
assert_eq "600" "$policy_mode" "initialized policy has mode 0600"
run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$POLICY_FILE"
pass "default sandbox policy passes validation"

# Validate bundled template directly as well.
run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$POLICY_TEMPLATE"
pass "bundled references/sandbox-policy.json passes validation"

# Reject stdin, symlink, allow_portal_view=true (including mixed case), and multi-document JSON.
if run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "-" >/dev/null 2>&1; then
  fail "should reject stdin '-' as policy"
else
  pass "rejects stdin '-' as policy"
fi

ln -s "$POLICY_FILE" "$TEST_ROOT/policy-link.json"
if run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$TEST_ROOT/policy-link.json" >/dev/null 2>&1; then
  fail "should reject symlink policy"
else
  pass "rejects symlink policy"
fi

cat > "$TEST_ROOT/bad-portal-policy.json" <<'JSON'
{"allowed_operations":["desktop.observe"],"allow_portal_view":true}
JSON
if run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$TEST_ROOT/bad-portal-policy.json" >/dev/null 2>&1; then
  fail "should reject allow_portal_view=true in sandbox policy"
else
  pass "rejects allow_portal_view=true in sandbox policy"
fi

cat > "$TEST_ROOT/bad-portal-case-policy.json" <<'JSON'
{"allowed_operations":["desktop.observe"],"Allow_Portal_View":true}
JSON
if run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$TEST_ROOT/bad-portal-case-policy.json" >/dev/null 2>&1; then
  fail "should reject case-variant Allow_Portal_View=true (jq)"
else
  pass "rejects case-variant Allow_Portal_View=true (jq)"
fi

# Verify python3 fallback path accepts valid policy (positive control) and rejects case-variant Allow_Portal_View=true.
NO_JQ_BIN="$TEST_ROOT/no-jq-bin"
mkdir -p "$NO_JQ_BIN"
for tool in bash env wc cat dirname basename mkdir chmod mv rm cp mktemp; do
  tpath="$(PATH="$HOST_PATH" command -v "$tool" 2>/dev/null || true)"
  [[ -n "$tpath" ]] && ln -s "$tpath" "$NO_JQ_BIN/$tool"
done
if [[ -x /usr/bin/python3 ]]; then
  ln -s /usr/bin/python3 "$NO_JQ_BIN/python3"
else
  tpath="$(PATH="$HOST_PATH" command -v python3 2>/dev/null || true)"
  [[ -n "$tpath" ]] && ln -s "$tpath" "$NO_JQ_BIN/python3"
fi
if env PATH="$NO_JQ_BIN" "$MCP_WRAPPER_BIN" --validate-policy --policy "$POLICY_FILE" >/dev/null 2>&1; then
  pass "accepts valid policy (python3 fallback positive control)"
else
  fail "python3 fallback should accept valid policy"
fi
if env PATH="$NO_JQ_BIN" "$MCP_WRAPPER_BIN" --validate-policy --policy "$TEST_ROOT/bad-portal-case-policy.json" >/dev/null 2>&1; then
  fail "should reject case-variant Allow_Portal_View=true (python3 fallback)"
else
  pass "rejects case-variant Allow_Portal_View=true (python3 fallback)"
fi

cat > "$TEST_ROOT/multi-doc-policy.json" <<'JSON'
{"allowed_operations":["desktop.observe"],"allow_portal_view":true}
{"allowed_operations":["desktop.observe"],"allow_portal_view":false}
JSON
if run_env "$MCP_WRAPPER_BIN" --validate-policy --policy "$TEST_ROOT/multi-doc-policy.json" >/dev/null 2>&1; then
  fail "should reject concatenated multi-document JSON policy"
else
  pass "rejects concatenated multi-document JSON policy"
fi

# --build-mcp resolves relative --output paths from caller's cwd (not repo_dir).
FAKE_REPO="$TEST_ROOT/fake-repo"
CALLER_CWD="$TEST_ROOT/caller-cwd"
mkdir -p "$FAKE_REPO" "$CALLER_CWD"
printf 'module example.com/fake\n' > "$FAKE_REPO/go.mod"
(
  cd "$CALLER_CWD"
  PATH="$FAKE_GO_BIN:$HOST_PATH" "$MCP_WRAPPER_BIN" --build-mcp "$FAKE_REPO" --output "./rel-out/robotgo-mcp" >/dev/null 2>&1
)
if [[ -x "$CALLER_CWD/rel-out/robotgo-mcp" ]]; then
  pass "--build-mcp resolves relative --output path relative to caller cwd"
else
  fail "--build-mcp failed to write relative --output path"
fi

# Auto-start headless Sway BEFORE exec'ing robotgo-mcp, keep stdout strictly MCP-only,
# preserve piped MCP stdin untouched, and verify all host display/bus/portal env vars are stripped.
mcp_req='{"jsonrpc":"2.0","id":1,"method":"initialize"}'
if ! mcp_stdout="$(printf '%s\n' "$mcp_req" | run_env "$MCP_WRAPPER_BIN" --policy "$POLICY_FILE" 2>"$FAKE_LOG/mcp-wrapper.stderr")"; then
  cat "$FAKE_LOG/mcp-wrapper.stderr" >&2 || true
  fail "robotgo-mcp-sandbox failed to auto-start and exec robotgo-mcp"
  mcp_stdout=""
fi
assert_eq '{"jsonrpc":"2.0","id":1,"result":{"ok":true}}' "$mcp_stdout" "wrapper keeps stdout strictly clean for MCP JSON-RPC frames"
assert_eq "$mcp_req" "$(cat "$FAKE_LOG/mcp.stdin")" "wrapper preserves MCP stdio stdin untouched during auto-start"

mcp_env="$(cat "$FAKE_LOG/mcp.env")"
mcp_args="$(cat "$FAKE_LOG/mcp.args")"
assert_contains "$mcp_env" "XDG_RUNTIME_DIR=$FAKE_RUNTIME/robotgo-sandbox" "robotgo-mcp pinned to sandbox XDG_RUNTIME_DIR"
assert_contains "$mcp_env" "WAYLAND_DISPLAY=wayland-sandbox" "robotgo-mcp pinned to wayland-sandbox"
assert_contains "$mcp_env" "SWAYSOCK=$FAKE_RUNTIME/robotgo-sandbox/sway.sock" "robotgo-mcp pinned to sandbox SWAYSOCK"
assert_contains "$mcp_env" "XDG_CURRENT_DESKTOP=sway" "robotgo-mcp pinned to XDG_CURRENT_DESKTOP=sway"
assert_contains "$mcp_env" "ROBOTGO_DISABLE_PORTAL=1" "robotgo-mcp disables portal fallback in sandbox"
assert_not_line_prefix "$mcp_env" "DISPLAY=" "robotgo-mcp strips host DISPLAY"
assert_not_line_prefix "$mcp_env" "WAYLAND_SOCKET=" "robotgo-mcp strips host WAYLAND_SOCKET"
assert_not_line_prefix "$mcp_env" "I3SOCK=" "robotgo-mcp strips host I3SOCK"
assert_not_line_prefix "$mcp_env" "HYPRLAND_INSTANCE_SIGNATURE=" "robotgo-mcp strips host Hyprland env"
assert_not_line_prefix "$mcp_env" "XAUTHORITY=" "robotgo-mcp strips host XAUTHORITY"
assert_not_line_prefix "$mcp_env" "DBUS_SESSION_BUS_ADDRESS=" "robotgo-mcp strips host DBUS_SESSION_BUS_ADDRESS"
assert_not_line_prefix "$mcp_env" "AT_SPI_BUS_ADDRESS=" "robotgo-mcp strips host AT_SPI_BUS_ADDRESS"
assert_not_line_prefix "$mcp_env" "ROBOTGO_FORCE_PORTAL=" "robotgo-mcp strips host ROBOTGO_FORCE_PORTAL"
assert_not_line_prefix "$mcp_env" "ROBOTGO_WAYLAND_BACKEND=" "robotgo-mcp strips host ROBOTGO_WAYLAND_BACKEND"
assert_not_line_prefix "$mcp_env" "XDG_SESSION_DESKTOP=" "robotgo-mcp strips host XDG_SESSION_DESKTOP"
assert_contains "$mcp_args" "-policy" "robotgo-mcp receives -policy"
assert_contains "$mcp_args" "$POLICY_FILE" "robotgo-mcp receives policy path"
assert_contains "$mcp_args" "-allow-image-content" "robotgo-mcp enables -allow-image-content by default"

# Verify --no-image-content omits -allow-image-content.
run_env "$MCP_WRAPPER_BIN" --policy "$POLICY_FILE" --no-image-content >/dev/null 2>&1
mcp_args_noimg="$(cat "$FAKE_LOG/mcp.args")"
assert_not_contains "$mcp_args_noimg" "-allow-image-content" "--no-image-content omits -allow-image-content"

# Clean stop after auto-start.
run_env "$SANDBOX_BIN" stop

# --- 9. Opt-in isolated --xwayland lifecycle, single-socket binding, and host collision denial ---
# Host DISPLAY collision variants (:99, :99.0, unix:99, unix:99.0) and leading-zero (:077) must fail closed.
for bad_xwl_case in \
  ":99|:99" \
  ":99|:99.0" \
  ":99|unix:99" \
  ":99|unix:99.0" \
  ":077|:99"; do
  sandbox_d="${bad_xwl_case%%|*}"
  host_d="${bad_xwl_case#*|}"
  printf '%s\n' "$sandbox_d" > "$FAKE_LOG/fake_xwayland_display"
  if run_env env DISPLAY="$host_d" "$SANDBOX_BIN" start --xwayland >/dev/null 2>&1; then
    fail "start --xwayland should reject sandbox=$sandbox_d against host DISPLAY=$host_d"
  else
    pass "start --xwayland rejects sandbox=$sandbox_d against host DISPLAY=$host_d"
  fi
done
rm -f "$FAKE_LOG/fake_xwayland_display"
if [[ -e "$FAKE_RUNTIME/robotgo-sandbox/xwayland.display" ]]; then
  fail "failed start --xwayland left stale xwayland.display behind"
else
  pass "failed start --xwayland cleans up runtime state"
fi

# Clean opt-in start --xwayland on isolated :77.
run_env "$SANDBOX_BIN" start --xwayland
xwl_conf="$(cat "$FAKE_LOG/sway.conf.copy")"
assert_contains "$xwl_conf" "xwayland enable" "start --xwayland writes xwayland enable in sway.conf"
xwl_status="$(run_env "$SANDBOX_BIN" status)"
assert_contains "$xwl_status" "xwayland=enabled" "status reports xwayland=enabled"
assert_contains "$xwl_status" "display=:77" "status reports isolated sandbox display :77"

# Plain 'start' (as invoked by robotgo-mcp-sandbox) remains idempotent while --xwayland is active.
if run_env "$SANDBOX_BIN" start >/dev/null 2>&1; then
  pass "plain start remains idempotent when sandbox runs with --xwayland"
else
  fail "plain start should succeed when sandbox already runs with --xwayland"
fi

# bwrap binds ONLY the single sandbox X11 socket at fixed /tmp/.X11-unix/X77, never host X99.
run_env "$SANDBOX_BIN" run --ephemeral -- /usr/bin/dummy-x11-app
bwrap_xwl_args="$(cat "$FAKE_LOG/bwrap.args")"
assert_contains "$bwrap_xwl_args" $'--bind\n'"$FAKE_X11_DIR/X77"$'\n/tmp/.X11-unix/X77' "bwrap binds single sandbox X11 socket to /tmp/.X11-unix/X77"
assert_not_contains "$bwrap_xwl_args" "X99" "bwrap never exposes host X11 socket X99"
assert_contains "$bwrap_xwl_args" $'--setenv\nDISPLAY\n:77' "bwrap sets sandbox DISPLAY=:77"
assert_contains "$bwrap_xwl_args" $'--setenv\nQT_QPA_PLATFORM\nwayland;xcb' "bwrap enables Qt Wayland-first xcb fallback under --xwayland"

# Flatpak enables --socket=x11 with outer DISPLAY=:77 (never host :99) and unsets XAUTHORITY.
run_env "$SANDBOX_BIN" run --profile fp-xwl --flatpak -- org.example.X11App
fp_xwl_args="$(cat "$FAKE_LOG/flatpak.args")"
fp_xwl_env="$(cat "$FAKE_LOG/flatpak.env")"
assert_contains "$fp_xwl_args" "--socket=x11" "flatpak enables --socket=x11 when sandbox runs with --xwayland"
assert_contains "$fp_xwl_args" "--nosocket=fallback-x11" "flatpak keeps --nosocket=fallback-x11"
assert_contains "$fp_xwl_args" "--unset-env=XAUTHORITY" "flatpak unsets XAUTHORITY"
assert_contains "$fp_xwl_env" "DISPLAY=:77" "flatpak outer env pins DISPLAY=:77"
assert_not_contains "$fp_xwl_env" "DISPLAY=:99" "flatpak outer env never leaks host DISPLAY=:99"

# robotgo-mcp-sandbox MUST remain strictly Wayland-only even when --xwayland is active.
printf '%s\n' "$mcp_req" | run_env "$MCP_WRAPPER_BIN" --policy "$POLICY_FILE" >/dev/null 2>&1
mcp_xwl_env="$(cat "$FAKE_LOG/mcp.env")"
assert_not_line_prefix "$mcp_xwl_env" "DISPLAY=" "robotgo-mcp-sandbox strips DISPLAY even when sandbox runs with --xwayland"

# Tampered/symlinked X11 socket must fail closed on run and report xwayland=invalid in status.
mv "$FAKE_X11_DIR/X77" "$FAKE_X11_DIR/X77.real"
ln -s "$FAKE_X11_DIR/X99" "$FAKE_X11_DIR/X77"
if run_env "$SANDBOX_BIN" run --ephemeral -- /usr/bin/dummy-x11-app >/dev/null 2>&1; then
  fail "run should reject symlinked sandbox X11 socket X77 -> X99"
else
  pass "run rejects symlinked sandbox X11 socket X77 -> X99"
fi
invalid_status="$(run_env "$SANDBOX_BIN" status)"
assert_contains "$invalid_status" "xwayland=invalid" "status reports xwayland=invalid when X11 socket is tampered"
rm -f "$FAKE_X11_DIR/X77"
mv "$FAKE_X11_DIR/X77.real" "$FAKE_X11_DIR/X77"

# status --quiet emits no stdout and returns 0 when running, 1 when stopped.
quiet_out="$(run_env "$SANDBOX_BIN" status --quiet)"
if [[ -z "$quiet_out" ]]; then
  pass "status --quiet succeeds silently when sandbox is running"
else
  fail "status --quiet printed unexpected output: $quiet_out"
fi

# wf-recorder defaults to damage-driven capture (no -D); opt-in via ROBOTGO_SANDBOX_VIEW_NO_DAMAGE=1.
run_env "$SANDBOX_BIN" view
wf_default_args="$(cat "$FAKE_LOG/wf-recorder.args")"
assert_not_contains "$wf_default_args" $'\n-D\n' "wf-recorder omits -D by default (damage-driven low idle CPU)"
ROBOTGO_SANDBOX_VIEW_NO_DAMAGE=1 run_env "$SANDBOX_BIN" view
wf_nodamage_args="$(cat "$FAKE_LOG/wf-recorder.args")"
assert_contains "$wf_nodamage_args" "-D" "ROBOTGO_SANDBOX_VIEW_NO_DAMAGE=1 opts into -D"

# robotgo-mcp-sandbox passes through --transport and --unix-socket flags while keeping host env stripped.
printf '%s\n' "$mcp_req" | run_env "$MCP_WRAPPER_BIN" --policy "$POLICY_FILE" --transport=unix --unix-socket="$FAKE_RUNTIME/mcp.sock" >/dev/null 2>&1
mcp_transport_args="$(cat "$FAKE_LOG/mcp.args")"
assert_contains "$mcp_transport_args" $'-transport\nunix' "robotgo-mcp-sandbox forwards --transport=unix"
assert_contains "$mcp_transport_args" "$FAKE_RUNTIME/mcp.sock" "robotgo-mcp-sandbox forwards --unix-socket"

run_env "$SANDBOX_BIN" stop
if run_env "$SANDBOX_BIN" status --quiet >/dev/null 2>&1; then
  fail "status --quiet should return non-zero when sandbox is stopped"
else
  pass "status --quiet returns non-zero when sandbox is stopped"
fi

printf '\nSummary: %d passed, %d failed\n' "$PASSES" "$FAILURES"
(( FAILURES == 0 ))
