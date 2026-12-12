# Setup, MCP Registration, and Policy Reference

Follow this reference when installing the `robotgo-sandbox` scripts on a Linux/Wayland workstation, wiring `robotgo-mcp-sandbox` into an MCP client, or updating the sandbox policy as new `robotgo` capabilities land.

## 1. Install scripts into `~/.local/bin`

From a local `robotgo` checkout:

```bash
install -d -m 0755 "$HOME/.local/bin"
install -m 0755 skills/robotgo-sandbox/scripts/robotgo-sandbox "$HOME/.local/bin/robotgo-sandbox"
install -m 0755 skills/robotgo-sandbox/scripts/robotgo-mcp-sandbox "$HOME/.local/bin/robotgo-mcp-sandbox"
```

If you prefer live updates from the repository checkout, symlink instead of copying. Ensure `~/.local/bin` is on `PATH`.

## 2. Build the CGO/Wayland `robotgo-mcp` binary

Headless Sway uses native `wlr-screencopy` and virtual input protocols, which require the CGO Wayland build tag (`-tags wayland`):

```bash
robotgo-mcp-sandbox --build-mcp /path/to/robotgo
```

This builds `./cmd/robotgo-mcp` with `CGO_ENABLED=1 go build -tags wayland` into `${ROBOTGO_MCP_INSTALL_PATH:-$HOME/.local/bin/robotgo-mcp}`.

## 3. Initialize the strict sandbox policy

Create the default strict policy at `${XDG_CONFIG_HOME:-$HOME/.config}/robotgo-sandbox/policy.json` (mode `0600`) from [`sandbox-policy.json`](sandbox-policy.json):

```bash
robotgo-mcp-sandbox --init-policy
robotgo-mcp-sandbox --validate-policy
```

The baseline policy is valid immediately with `cmd/robotgo-mcp` and grants bounded `desktop.observe`, `desktop.view` (full display on display `0`), `pointer.move`, `pointer.click`, `pointer.scroll`, `pointer.drag`, and `keyboard.type-text`. It explicitly keeps `allow_portal_view` disabled because headless Sway uses native `wlr-screencopy`.

## 4. Register in your MCP client

Configure your MCP host (stdio transport, no network URL) to invoke `robotgo-mcp-sandbox`:

```json
{
  "mcpServers": {
    "robotgo-sandbox": {
      "command": "robotgo-mcp-sandbox",
      "args": []
    }
  }
}
```

If your MCP host does not include `~/.local/bin` on its default `PATH`, use the absolute path to `robotgo-mcp-sandbox` and set `ROBOTGO_MCP_BIN` / `ROBOTGO_SANDBOX_BIN` in the server's `env` map.

What `robotgo-mcp-sandbox` guarantees at startup:

1. Validates the policy JSON file (regular file, bounded size, not stdin `-`, `allow_portal_view` not enabled).
2. Auto-starts an empty headless Sway instance on `$XDG_RUNTIME_DIR/robotgo-sandbox/` (`0700`) **before** `exec`'ing `robotgo-mcp`, so `agent.NewSession`'s immutable capability catalog always detects the live isolated Wayland backend.
3. Strips host `WAYLAND_DISPLAY`, `WAYLAND_SOCKET`, `DISPLAY`, `SWAYSOCK`, `I3SOCK`, `HYPRLAND_INSTANCE_SIGNATURE`, `XAUTHORITY`, `DBUS_SESSION_BUS_ADDRESS`, `AT_SPI_BUS_ADDRESS`, `ROBOTGO_FORCE_PORTAL`, `ROBOTGO_WAYLAND_BACKEND`, and `XDG_SESSION_DESKTOP`, pinning `robotgo-mcp` strictly to `wayland-sandbox`, `sway.sock`, `XDG_CURRENT_DESKTOP=sway`, and `ROBOTGO_DISABLE_PORTAL=1`.
4. Sends all wrapper diagnostics to `stderr`, keeping `stdout` exclusively for MCP JSON-RPC frames.

## 5. Optional agent discoverability in user dotfiles

To make future agent sessions discover the sandbox automatically:

1. Copy or symlink `skills/robotgo-sandbox` into your agent skills directory (for example `~/.agents/skills/robotgo-sandbox`).
2. Add a concise pointer in your global `AGENTS.md`:
   ```markdown
   - **Autonomous GUI control (Linux/Wayland):** use the `robotgo-sandbox` skill to launch apps inside headless Sway + `bwrap` and drive them via `robotgo-mcp-sandbox` instead of touching the host desktop or real `$HOME`.
   ```

## 6. Focus-scoping options and upcoming `robotgo` policy capabilities

`cmd/robotgo-mcp` decodes policy JSON with `DisallowUnknownFields()`, so only enable fields supported by your built `robotgo-mcp` binary:

- **Available today (`keyboard.chord`, `pointer.move-relative`, and `hold.acquire`/`hold.release`):**
  - **App-identity window matchers:** configure `allowed_windows` entries with `"kind": "app"`, `"app_id": "<wayland-app-id-or-wm-class>"`, and optional `"expected_title"` + `"title_match"` (`"exact"`, `"prefix"`, or `"contains"`), alongside `allowed_keys`, `allowed_modifiers`, and `max_chord_keys` (or `max_relative_distance`, `max_relative_steps`, and `max_relative_duration_ms` for `pointer.move-relative`).
  - **Explicit unscoped focus for isolated sandboxes:** set `"allow_unscoped_focus": true` to allow `keyboard.chord`, `pointer.move-relative`, and `hold.acquire` inside a single-purpose headless Sway sandbox without static PIDs or active-window matchers. Note: `agent/policy.go` forbids combining `"allow_unscoped_focus": true` with app-identity `allowed_windows` entries — choose one scoping mode or the other.
  - **Time-bounded input hold leases:** add `"hold.acquire"` and `"hold.release"` with `"max_hold_ms"` (e.g. `15000`, hard cap `60000`), `"max_concurrent_holds"` (e.g. `3`), and `allowed_mouse_buttons`/`allowed_modifiers`/`allowed_keys`, then pass `require_hold_id` on follow-up `pointer.move`, `pointer.move-relative`, and `desktop.view` calls.

## 7. Opt-in app compatibility overrides

By default `robotgo-sandbox` disables XWayland (`xwayland disable`) and Flatpak session D-Bus (`--no-session-bus`). Two explicit opt-ins handle legacy-X11 and GNOME 48+ Flatpak apps without weakening those defaults:

- **Sandbox-private XWayland (`robotgo-sandbox start --xwayland`):** starts XWayland inside headless Sway, records its isolated `DISPLAY` (`:<N>`), rejects any collision with host `DISPLAY`, and binds only `/tmp/.X11-unix/X<N>` into `bwrap` and Flatpak apps. `robotgo-mcp-sandbox` continues stripping `DISPLAY` unconditionally.
- **Flatpak sub-sandbox portal (`robotgo-sandbox run --flatpak --flatpak-portal -- <app-id>`):** uses `--sandbox --session-bus --talk-name=org.freedesktop.portal.Flatpak --no-documents-portal` so `libglycin` / `flatpak-spawn --sandbox` apps (such as GIMP 3) run while blocking host `org.freedesktop.secrets`, `FileManager1`, and `org.freedesktop.Flatpak` (`--host`). Only enable when required: Flatpak's `xdg-dbus-proxy` exposes `org.freedesktop.portal.Desktop` (`OpenURI`, `FileChooser`, `Screenshot`/`ScreenCast`, `Notification`, `Secret`) alongside `--session-bus`, and `--sandbox` also drops non-CLI manifest permissions such as `--share=network` and `--device=dri`.

## 8. Runtime verification checklist (on a real Wayland/Sway host)

```bash
robotgo-sandbox start
robotgo-sandbox status
robotgo-sandbox resize 1920x1080
robotgo-sandbox run --ephemeral -- sh -c 'pwd && ls -la "$HOME" && env | sort'
robotgo-sandbox view   # close mpv window when finished
robotgo-sandbox stop
```

Verify that:

- Inside `run`, `$HOME` is `/home/sandbox` and the real host home directory is inaccessible.
- Host Sway outputs and physical `seat0` cursor/focus are completely untouched.
- Moving the read-only `mpv` viewer window across scaled host outputs does not alter `HEADLESS-1` logical dimensions (`robotgo-sandbox status`).
