#!/usr/bin/env bash
# Runs Project Bishop live headless Sway (Wayland-only), live Xvfb (X11-only),
# -race stress tests, and core latency benchmarks in isolated temporary state.
set -euo pipefail

cd "$(dirname "$0")/.."

echo "=== 1) Project Bishop -race concurrency stress ==="
go test -race -count=3 -timeout=2m ./agent -run '^TestBishopRaceStress$' -v

echo "=== 2) Project Bishop core latency benchmarks ==="
go test -run='^$' -bench='^BenchmarkSwayIPCActiveWindowIdentity$' -benchmem .
go test -run='^$' -bench='^Benchmark(DamageRingLatestSnapshot1080p|SessionView1080pIfChangedSince|SessionView1080pTo540pJPEG)$' -benchmem ./agent

if command -v xvfb-run >/dev/null 2>&1; then
  echo "=== 3) Live X11 (Xvfb, WAYLAND_DISPLAY unset) Bishop E2E ==="
  xvfb-run -a -s "-screen 0 1280x720x24 -nolisten tcp -noreset" \
    env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET -u SWAYSOCK -u I3SOCK \
      -u HYPRLAND_INSTANCE_SIGNATURE -u XDG_SESSION_TYPE -u XDG_SESSION_DESKTOP \
      -u AT_SPI_BUS_ADDRESS -u ROBOTGO_FORCE_PORTAL -u ROBOTGO_WAYLAND_BACKEND \
    ROBOTGO_REQUIRE_BISHOP_X11_E2E=1 \
    go test -race -tags x11integration -run '^TestBishopX11LiveE2E$' -count=1 -timeout=45s -v ./agent
else
  echo "=== 3) Skipping X11 E2E (xvfb-run not installed) ==="
fi

if command -v sway >/dev/null 2>&1; then
  echo "=== 4) Live Headless Sway (HEADLESS-1, DISPLAY unset) Bishop E2E ==="
  rt_dir="$(mktemp -d "${TMPDIR:-/tmp}/robotgo-bishop-sway.XXXXXX")"
  chmod 700 "$rt_dir"
  sway_pid=""
  cleanup() {
    if [[ -n "$sway_pid" ]] && kill -0 "$sway_pid" 2>/dev/null; then
      kill -TERM "$sway_pid" 2>/dev/null || true
      for _ in $(seq 1 25); do
        kill -0 "$sway_pid" 2>/dev/null || break
        sleep 0.1
      done
      if kill -0 "$sway_pid" 2>/dev/null; then
        kill -KILL "$sway_pid" 2>/dev/null || true
      fi
      wait "$sway_pid" 2>/dev/null || true
    fi
    rm -rf -- "$rt_dir"
  }
  trap 'cleanup; exit 130' INT
  trap 'cleanup; exit 143' TERM
  trap cleanup EXIT

  cat >"$rt_dir/sway.conf" <<'EOF'
xwayland disable
output HEADLESS-1 mode 1280x720@60Hz scale 1
exec sh -c 'printf "%s\n%s\n" "$WAYLAND_DISPLAY" "$SWAYSOCK" > "$XDG_RUNTIME_DIR/ready.tmp" && mv -f "$XDG_RUNTIME_DIR/ready.tmp" "$XDG_RUNTIME_DIR/ready"'
EOF
  env -i \
    PATH="$PATH" \
    HOME="$rt_dir" \
    XDG_RUNTIME_DIR="$rt_dir" \
    WLR_BACKENDS=headless \
    WLR_RENDERER=pixman \
    WLR_RENDERER_ALLOW_SOFTWARE=1 \
    WLR_LIBINPUT_NO_DEVICES=1 \
    XDG_SESSION_TYPE=wayland \
    XDG_CURRENT_DESKTOP=sway \
    sway -c "$rt_dir/sway.conf" >"$rt_dir/sway.log" 2>&1 &
  sway_pid=$!

  for _ in $(seq 1 250); do
    [[ -f "$rt_dir/ready" ]] && break
    sleep 0.02
  done
  [[ -f "$rt_dir/ready" ]] || { cat "$rt_dir/sway.log" >&2; exit 1; }
  {
    IFS= read -r wl_disp
    IFS= read -r sway_sock
  } <"$rt_dir/ready"

  env -u DISPLAY -u WAYLAND_SOCKET -u I3SOCK -u HYPRLAND_INSTANCE_SIGNATURE \
    -u XAUTHORITY -u DBUS_SESSION_BUS_ADDRESS -u AT_SPI_BUS_ADDRESS \
    -u ROBOTGO_FORCE_PORTAL -u ROBOTGO_WAYLAND_BACKEND -u XDG_SESSION_DESKTOP \
    XDG_RUNTIME_DIR="$rt_dir" \
    WAYLAND_DISPLAY="$wl_disp" \
    SWAYSOCK="$sway_sock" \
    XDG_SESSION_TYPE=wayland \
    XDG_CURRENT_DESKTOP=sway \
    ROBOTGO_DISABLE_PORTAL=1 \
    ROBOTGO_REQUIRE_BISHOP_WAYLAND_E2E=1 \
    go test -race -tags "wayland integration" -run '^TestBishopWaylandLiveE2E$' -count=1 -timeout=45s -v ./agent

  cleanup
  trap - EXIT INT TERM
else
  echo "=== 4) Skipping Headless Sway E2E (sway not installed) ==="
fi
