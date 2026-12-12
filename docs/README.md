# Docs

Use the following documents as the primary entry points:

- [Workflow conventions](workflow_conventions.md) for Linear planning, branches,
  pull requests, CI, reviewer feedback, merges, and cleanup.
- [Test guide](../TEST.md) for validation commands and runtime prerequisites.
- [Product roadmap](plan/product-roadmap.md) for delivery phases.
- [GitHub-independent delivery plan](plan/github-exit.md) and its
  [primary-source feasibility research](plan/github-exit-feasibility.md) for
  P015's accepted full exit, new module identity, preserved gates and unapproved
  hosting/runner decisions. This is a plan, not a completed cutover.
- [Stable release readiness](plan/stable-release-readiness.md) for the
  `v1.0.0-rc.2` to `v1.0.0` decision, API freeze, platform claims, and
  exact-evidence gates.
- [v1.0.0 notes](releases/v1.0.0.md) for installation,
  support-scope, migration, privacy, and final tag-evidence requirements.
- [v1.0.3 maintenance notes](releases/v1.0.3.md) for the compatible imgo upgrade
  and preserved image serialization and filename contracts.
- [v1.0.2 maintenance notes](releases/v1.0.2.md) for scale-resource cleanup,
  CGO ownership decomposition and dependency updates.
- [v1.0.1 patch notes](releases/v1.0.1.md) for compatible upstream and capture
  fixes, unchanged support limits, and fresh patch-release evidence requirements.
- [Public Go API compatibility](compatibility/public-api.md) for stable package
  discovery, platform/build-tag manifests, the blocking CI gate, and the
  intentional baseline-update policy.
- [Strict interfaces and CGO decomposition plan](plan/strict-api-migration.md)
  and its [complete root helper inventory](plan/strict-api-inventory.json) for
  native ownership seams, compatibility-preserving decomposition, and checked
  migration families across frozen build variants.
- [Runtime Compatibility Matrix v1](compatibility/runtime-v1.md) and its
  [machine-readable contract](compatibility/runtime-v1.json) for the exact
  supported, evidence-pending, and not-claimed platform scopes.
- [Protected real-compositor evidence plan](plan/real-compositor-evidence.md)
  for ephemeral GNOME/KDE portal and Sway/wlroots native runner contracts,
  sanitized manifests, real portal consent where supported, and protected
  runtime gates.
- [Agentic desktop automation plan](plan/agentic-desktop-automation.md) for the
  session, policy, observe-act-verify, and adapter architecture.
- [Agent adapter and evaluation plan](plan/agent-adapter-evaluation.md) for the
  local MCP stdio boundary, default-deny policy, visual-query projection,
  privacy guarantees, and hermetic protocol evidence.
- [Safe agent visual conditions plan](plan/agent-visual-conditions.md) for
  explicit-observation color search, bounded region waits, quotas, and cleanup.
- [Autonomous GUI control plan](plan/autonomous-gui-control.md) for bounded
  scroll, drag, shortcut, and activation actions followed by accessibility,
  explicit image, and OCR observation slices.
- [Verified adaptive workflows plan](plan/verified-adaptive-workflows.md) for
  observation-bound semantic actions and the resolve/validate/authorize/
  execute/verify/prove product sequence.
- [Explicit window identity plan](plan/explicit-window-identity.md) for
  error-returning active handle/PID queries and compositor-aware Wayland
  semantics plus protected Hyprland active-window geometry evidence.
- [Wayland window-helper lifecycle plan](plan/wayland-window-helper-lifecycle.md)
  for bounded compositor commands, error-cause fidelity, and descendant
  cleanup evidence.
- [Wayland status](wayland-tasks.md) for backend support and open Wayland work.
- [Isolated headless Sway sandbox](wayland-sandbox.md) and the portable
  [`robotgo-sandbox` skill](../skills/robotgo-sandbox/SKILL.md) for running
  `robotgo-mcp` on Linux/Wayland without sharing host `seat0` or real `$HOME`.
- [Upstream compatibility audit](compatibility/upstream-master.md) for
  selectively adopted and intentionally rejected upstream changes.

API details are available through examples and Go documentation. Lasting
backend behavior and support contracts are documented in this directory.

## Wayland Portal

RobotGo capture flow on Linux:

1. Wayland: use native `wlr-screencopy` (DMA-BUF or wl_shm).
2. If Wayland capture is unavailable/fails, fallback to portal screenshot.
3. X11: use X11 capture path.

Portal fallback needs `xdg-desktop-portal` and a matching desktop backend.
Use `ROBOTGO_FORCE_PORTAL=1` to force portal capture in tests/environments.

```go
bit, err := robotgo.CaptureScreen(0, 0, 100, 100)
if err != nil {
    // handle error
}
defer robotgo.FreeBitmap(bit)
```

`portal.Capture(...)` exists behind the `linux,portal` build tag and is mainly
for the explicit portal package path.
