---
name: robotgo-sandbox
description: Provision, launch, and watch an isolated headless Sway + bubblewrap (bwrap) desktop sandbox for robotgo-mcp on Linux/Wayland. Use when setting up local sandbox scripts and fail-closed MCP registration, launching GUI or Flatpak apps without touching host seat0 or real $HOME, resizing HEADLESS-1, or opening the read-only viewer.
---

# RobotGo Headless Sway Sandbox

Run autonomous GUI sessions inside a private `WLR_BACKENDS=headless` Sway compositor and `bwrap` filesystem sandbox so `robotgo-mcp` never steals host focus, moves the host cursor on `seat0`, or reads the user's real `$HOME`.

## Bundled assets

- [`scripts/robotgo-sandbox`](scripts/robotgo-sandbox): lifecycle (`start`, `stop`, `status`, `resize`), isolated app launcher (`run` via `bwrap` or Flatpak), and viewer (`view`).
- [`scripts/robotgo-mcp-sandbox`](scripts/robotgo-mcp-sandbox): fail-closed MCP wrapper that strips host `WAYLAND_DISPLAY`/`DISPLAY`, auto-starts empty headless Sway before `agent.NewSession`, and validates policy JSON.
- [`references/sandbox-policy.json`](references/sandbox-policy.json): strict baseline policy valid with current `robotgo-mcp`.
- [`references/setup-and-mcp.md`](references/setup-and-mcp.md): read this when installing onto a workstation, wiring MCP host configs, building `robotgo-mcp` with `-tags wayland`, or opting into `allow_unscoped_focus`, app-identity matchers, `pointer.move-relative`, and time-bounded input hold leases (`hold.acquire`/`hold.release`).

## 1. Inspect the workstation first

Before provisioning or running, verify prerequisites on the target Linux host:

```bash
for cmd in sway swaymsg bwrap flock wf-recorder mpv jq; do
  printf '%-12s %s\n' "$cmd" "$(command -v "$cmd" || echo missing)"
done
```

- `sway`, `swaymsg`, `bwrap`, and `flock` are required for headless isolation.
- `wf-recorder` and `mpv` provide the default zero-extra-daemon read-only viewer (`wayvnc` is optional for interactive takeover).
- `jq` or `python3` validates policy JSON and queries host Sway logical output geometry.
- `flatpak` is required only when launching Flatpak apps inside the sandbox.

Completion: required binaries exist on `PATH` and `XDG_RUNTIME_DIR` is set to an existing user-owned directory.

## 2. Provision locally (first-time setup)

Read [`references/setup-and-mcp.md`](references/setup-and-mcp.md) to:

1. Copy or symlink `scripts/robotgo-sandbox` and `scripts/robotgo-mcp-sandbox` into `~/.local/bin/`.
2. Build the CGO/Wayland `robotgo-mcp` binary (`robotgo-mcp-sandbox --build-mcp <robotgo-repo>`).
3. Initialize the strict policy file (`robotgo-mcp-sandbox --init-policy`).
4. Register `robotgo-mcp-sandbox` in the user's MCP client configuration (and add a short pointer in the user's global `AGENTS.md` if desired).

Completion: `robotgo-mcp-sandbox --validate-policy` passes and `robotgo-sandbox status` prints `status=stopped` (exit `1` before `start`) or `status=running` (exit `0` after `start`).

## 3. Operate the isolated sandbox

Start headless Sway (auto-matches the focused host Sway output's logical size at `scale=1`, or overrides with `--mode=WxH@Hz`):

```bash
robotgo-sandbox start
robotgo-sandbox start --mode=1920x1080@60
robotgo-sandbox start --xwayland          # opt-in isolated sandbox XWayland (default: disabled)
robotgo-sandbox resize 2560x1440
robotgo-sandbox status
```

Launch GUI apps inside the sandbox:

- **Default / disposable tasks (`--ephemeral`):** creates a temporary home directory and deletes it on exit. Use this for one-off checks, untrusted UIs, or clean-room tests.
- **Stateful workflows (`--profile <name>`):** persists isolated app state under `${XDG_DATA_HOME:-$HOME/.local/share}/robotgo-sandbox/profiles/<name>/` (e.g. a dedicated CAD/editor workspace or test browser profile).
- **Explicit data mounts and opt-in audio:** grant only narrow task directories with `--ro-dir <path>` (prefer read-only) or `--share-dir <path>` (read-write). Audio (PipeWire/PulseAudio) is **muted by default** because raw PipeWire also exposes capture streams; pass `--audio` only when audio playback is genuinely needed (`--mute` remains accepted as a backwards-compatible no-op).
- **Flatpak apps:** Flatpak cannot nest inside outer `bwrap`. Use `--flatpak -- <app-id>` (or `-- flatpak run <app-id>`); the wrapper validates the app ref, terminates options with `--`, and invokes `flatpak run` with `--die-with-parent`, `--nofilesystem=home`, `--nofilesystem=host`, `--nofilesystem=host-os`, `--nofilesystem=host-etc`, `--no-session-bus`, `--no-a11y-bus`, `--no-documents-portal`, and `--socket=wayland` pinned strictly to the sandbox socket and profile home.
- **Opt-in overrides (strict fail-closed defaults preserved):**
  - `start --xwayland`: enables an isolated sandbox-owned XWayland server on `HEADLESS-1` (for X11-dependent apps such as native Boosteroid) and binds **only** that single sandbox X11 socket (`/tmp/.X11-unix/X<N>`, never host `DISPLAY`). `robotgo-mcp-sandbox` remains strictly Wayland-only.
  - `run --flatpak --flatpak-portal`: replaces `--no-session-bus` with `--sandbox --session-bus --talk-name=org.freedesktop.portal.Flatpak --no-documents-portal` for GNOME 48+ / `libglycin` Flatpaks (such as GIMP 3) that invoke `flatpak-spawn --sandbox`. Host non-portal D-Bus services (`secrets`, `FileManager1`, `org.freedesktop.Flatpak` / `--host`) stay blocked. Trade-offs: Flatpak's `xdg-dbus-proxy` exposes `org.freedesktop.portal.Desktop` (`OpenURI`, `FileChooser`, `Screenshot`/`ScreenCast`, `Notification`, `Secret`) whenever `--session-bus` is active, and `--sandbox` drops non-CLI app manifest grants such as `--share=network` and `--device=dri` unless re-granted; keep this opt-in disabled by default.

```bash
robotgo-sandbox run --ephemeral -- glxgears
robotgo-sandbox run --profile blender-work --share-dir "$PWD/assets" -- blender
robotgo-sandbox run --profile browser-test --audio --flatpak -- org.mozilla.firefox
```

Watch the sandbox read-only on the host desktop:

```bash
robotgo-sandbox view
```

`view` streams `HEADLESS-1` via `wf-recorder` into a host `mpv` window. Moving `mpv` across host outputs with different scale factors (for example 4K `scale=1.5` and 1080p `scale=1.0`) scales only the viewer window and preserves `HEADLESS-1` logical coordinates. Pass `--backend wayvnc` only when explicit interactive loopback takeover (`127.0.0.1`) is required.

Stop the compositor when done (persistent profiles under `profiles/` are retained):

```bash
robotgo-sandbox stop
```

## Isolation guardrails

- Always run sandboxed apps with `--ephemeral` or a dedicated `--profile <name>`, and mount only narrow project directories with `--ro-dir` or `--share-dir`.
- Never mount the user's real `$HOME`, `/tmp` (mount only a dedicated subdirectory such as `/tmp/my-work`), system executable trees (`/usr`, `/bin`, `/sbin`, `/lib`, `/lib64`), credential directories (`~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.kube`, `~/.config/gcloud`), or primary browser profiles (`~/.mozilla`, `~/.config/google-chrome`, `~/.config/chromium`, `~/.config/BraveSoftware`, `~/.var/app`). `robotgo-sandbox` enforces this fail-closed.
- Keep `robotgo-mcp-sandbox` fail-closed: never fall back to host `WAYLAND_DISPLAY` or `DISPLAY`, and never enable `allow_portal_view` in the sandbox policy (headless Sway uses native `wlr-screencopy`).
- Clean up temporary files and stop unused sandboxes once a task finishes so no transient desktop state lingers.
