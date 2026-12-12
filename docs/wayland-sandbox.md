# Isolated Headless Sway Sandbox for `robotgo-mcp`

On Linux/Wayland workstations, running `robotgo-mcp` directly against the primary desktop session shares `seat0` with the physical mouse and keyboard and exposes the user's real `$HOME`. To support autonomous GUI workflows safely without adding Linux-only sandbox code to Go packages, RobotGo ships a portable agent skill and shell scripts outside Go build targets:

- **Agent skill:** [`skills/robotgo-sandbox/SKILL.md`](../skills/robotgo-sandbox/SKILL.md)
- **Setup & MCP registration guide:** [`skills/robotgo-sandbox/references/setup-and-mcp.md`](../skills/robotgo-sandbox/references/setup-and-mcp.md)
- **Sandbox CLI:** [`skills/robotgo-sandbox/scripts/robotgo-sandbox`](../skills/robotgo-sandbox/scripts/robotgo-sandbox)
- **Fail-closed MCP wrapper:** [`skills/robotgo-sandbox/scripts/robotgo-mcp-sandbox`](../skills/robotgo-sandbox/scripts/robotgo-mcp-sandbox)
- **Strict baseline policy:** [`skills/robotgo-sandbox/references/sandbox-policy.json`](../skills/robotgo-sandbox/references/sandbox-policy.json)

## Architecture

1. **Isolated headless compositor (`robotgo-sandbox start` / `stop` / `status` / `resize`):**
   - Runs `WLR_BACKENDS=headless` Sway (with `xwayland disable`) inside a private `$XDG_RUNTIME_DIR/robotgo-sandbox/` directory (`0700`) serialized via an exclusive `flock` on `.lifecycle.lock`, with deterministic `wayland-sandbox` and `sway.sock` endpoints.
   - Defaults `HEADLESS-1` to the logical size of the currently focused host Sway output at clean `scale=1` (overridable with `--mode=WxH@Hz` and live `resize WxH`).
   - Leaves host Sway outputs, bars, keybindings, and `seat0` completely untouched.
2. **Filesystem isolation (`robotgo-sandbox run`):**
   - Launches native Linux apps inside `bwrap` with `--clearenv`, a synthetic `/home/sandbox` bound to either an ephemeral temp directory (`--ephemeral`, default) or a named profile under `${XDG_DATA_HOME:-$HOME/.local/share}/robotgo-sandbox/profiles/<name>/` (`--profile <name>`).
   - Mounts only the sandbox Wayland socket, optional `/dev/dri`, opt-in PipeWire audio via `--audio` (muted by default because raw PipeWire also carries capture streams; `--mute` remains accepted as a no-op), and explicit `--share-dir`/`--ro-dir` mounts.
   - Refuses fail-closed to mount real `$HOME`, `/tmp` (mount only narrow subdirectories), system executable trees (`/usr`, `/bin`, `/sbin`, `/lib`, `/lib64`), ancestor directories of protected paths (such as `~/.config`, `~/.var`, or `$XDG_RUNTIME_DIR`), root/system subpaths, credential stores, or primary browser profiles.
   - Provides a dedicated `--flatpak` path with strict app-ref validation, `--` option termination, and hardened isolation (`--die-with-parent`, `--nofilesystem=home`, `--nofilesystem=host`, `--nofilesystem=host-os`, `--nofilesystem=host-etc`, `--no-session-bus`, `--no-a11y-bus`, `--no-documents-portal`, `--nosocket=x11/system-bus/ssh-auth/gpg-agent/pcsc/cups`, `--socket=wayland`) because Flatpak cannot nest inside outer `bwrap`.
3. **Read-only host viewer (`robotgo-sandbox view`):**
   - Streams `HEADLESS-1` via `wf-recorder` into a host `mpv` window using a private FIFO inside `$XDG_RUNTIME_DIR/robotgo-sandbox/` (cleaned up on exit).
   - Moving the viewer window across host monitors with different scale factors rescales only the host `mpv` viewport without modifying `HEADLESS-1` coordinates.
   - Supports a pluggable `--backend wayvnc` option (bound strictly to `127.0.0.1`) when explicit interactive takeover is needed.
4. **Fail-closed MCP wrapper (`robotgo-mcp-sandbox`):**
   - Strips host `WAYLAND_DISPLAY`, `WAYLAND_SOCKET`, `DISPLAY`, `SWAYSOCK`, `I3SOCK`, `HYPRLAND_INSTANCE_SIGNATURE`, `XAUTHORITY`, `DBUS_SESSION_BUS_ADDRESS`, `AT_SPI_BUS_ADDRESS`, `ROBOTGO_FORCE_PORTAL`, `ROBOTGO_WAYLAND_BACKEND`, and `XDG_SESSION_DESKTOP`, pinning `XDG_CURRENT_DESKTOP=sway` and `ROBOTGO_DISABLE_PORTAL=1`.
   - Auto-starts an empty headless Sway instance on the private sandbox socket before `exec`'ing the CGO/Wayland `robotgo-mcp` binary so `agent.NewSession` always discovers the isolated backend at startup.
   - Pins `ROBOTGO_DISABLE_PORTAL=1` and validates the strict policy JSON file before launch while keeping `stdout` strictly clean for MCP JSON-RPC frames.

## Platform-Neutrality Boundary

All Go packages under `go.izoone.com/robotgo` (including `agent`, `agent/mcpserver`, and `cmd/robotgo-mcp`) remain strictly cross-platform with zero dependency on `sway`, `bwrap`, `wf-recorder`, or `mpv`. The scripts and skill under `skills/robotgo-sandbox/` are opt-in Linux workstation tooling.

## Quick Start

See [`skills/robotgo-sandbox/references/setup-and-mcp.md`](../skills/robotgo-sandbox/references/setup-and-mcp.md) for installation, CGO/Wayland build steps (`robotgo-mcp-sandbox --build-mcp`), MCP host registration, and live verification.
