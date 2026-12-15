# RobotGo

[![CI: main](https://github.com/marang/robotgo/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/marang/robotgo/actions/workflows/go.yml?query=branch%3Amain)
[![Release](https://img.shields.io/github/v/release/marang/robotgo?include_prereleases&sort=semver)](https://github.com/marang/robotgo/releases)
[![Go Reference](https://pkg.go.dev/badge/go.izoone.com/robotgo.svg)](https://pkg.go.dev/go.izoone.com/robotgo)

<p align="center">
  <img src="docs/assets/robotgo-hero-transparent.png" alt="RobotGo desktop automation" width="100%">
</p>

RobotGo is a cross-platform desktop automation library for Go. It controls the
mouse and keyboard, captures screens and pixels, manages windows and processes,
and converts images and bitmaps.

## About this fork

> The canonical module is `go.izoone.com/robotgo`. This fork and the original
> `go-vgo/robotgo` are separate modules. Existing consumers must explicitly
> migrate imports from `github.com/marang/robotgo`; old releases stay immutable.

This fork has diverged substantially from the original implementation, chiefly
to make Linux automation Wayland-first without weakening macOS, Windows, or
Linux/X11 behavior. Relevant new upstream features are still reviewed
selectively, then adapted, hardened, and tested against this repository's
backend and error contracts rather than merged blindly.

Current technical differences include:

- Native Wayland `wlr-screencopy` capture with DMA-BUF/`wl_shm` selection and
  explicit freedesktop Screenshot and persistent ScreenCast/PipeWire portal
  paths.
- A consent-aware RemoteDesktop portal session client for explicit GNOME/KDE
  pointer and keyboard injection, with cancellable lifecycle and cleanup.
- Error-returning mouse, keyboard, capture, and window APIs alongside legacy
  compatibility APIs.
- Runtime capability reporting that probes live protocols and services and
  explains backend choice, fallback, and unsupported behavior.
- Sway, Hyprland, generic wlroots, and Wayland-core window backend resolution,
  with partial operations reported honestly instead of universal support being
  implied. Hyprland additionally supports reliable active-window maximize
  query, set, restore, and close through provider-aware `hyprctl` dispatch for
  both legacy `hyprlang` and Hyprland 0.55+ Lua configurations.
- A defined non-CGO contract: Pure-Go capture is available through CoreGraphics
  on macOS, native APIs on Windows, and X11. Windows and Linux/X11 additionally
  have keyboard/pointer backends; Wayland capture uses the consent-aware
  Screenshot portal while read-only display geometry uses bounded native
  `wl_output`/`xdg-output` queries. Unavailable GUI operations return
  `ErrNotSupported` rather than plausible zero values.
- Hermetic portal/compositor tests, tagged Wayland integration suites, and CI
  coverage for Linux, macOS, Windows, Wayland, portal, lint, and non-CGO modes.
- Open, auditable native and Go backend code, including explicit resource
  ownership, bounded waits, and fallback diagnostics.

Upstream authorship and history remain credited under
[Upstream and attribution](#upstream-and-attribution). Upstream URLs elsewhere
in that section are historical references, not installation or support links
for this fork.

## Features

| Area | Available functionality |
|---|---|
| Mouse | Move, relative move, smooth move, drag, click, button toggle, scroll, and location where the platform exposes it |
| Keyboard | Key taps and combinations, key state changes, text/Unicode input, delays, and clipboard-assisted input |
| Screen and pixels | Full/region capture, display bounds and scale, pixel/color queries, bitmap conversion and string helpers, image save, and region/tolerance color search |
| Windows | Active window, title, close, minimize/maximize, topmost queries/setters, bounds/client geometry, and compositor-specific Wayland variants where supported |
| Processes | Enumerate, inspect, find, activate, and terminate processes |
| Images | Go image/bitmap conversion, template helpers, encoding, saving, and optional OCR |
| Diagnostics | Versioned, sanitized build/backend, protocol-version, permission, fallback, remediation, and unsupported reporting |

Availability is platform- and backend-dependent. Prefer error-returning APIs
and inspect `GetRuntimeCapabilities` when an operation is required for a
workflow. `GetRuntimeDiagnostics` provides the stable machine-readable report;
`GetLinuxCapabilities` remains the compact Linux-specific view.

`Kill` accepts only a positive process identifier that fits the platform PID
range. Invalid values return `ErrInvalidPID` before any operating-system signal
or termination call; in particular, `Kill(0)` can never target a Unix process
group.

## Support overview

| Platform/session | Build | Current behavior |
|---|---|---|
| macOS | CGO-enabled default build | Native implementation plus blocking build/API/display and non-prompting permission/error contracts; bounded process- or CGWindowID-targeted semantic inspection is implemented through macOS Accessibility; permission-granted capture/input/window/semantic behavior remains evidence-pending |
| macOS | `CGO_ENABLED=0` | Blocking CoreGraphics bounds/Retina-scale and non-prompting permission diagnostics; pixel capture, Quartz input, Accessibility window operations, and bounded semantic inspection are implemented but permission-granted runtime evidence remains pending. [Media-key names and limits](docs/keys.md#pure-go-macos-media-keys); maximize/topmost remain unsupported. |
| Windows | CGO-enabled default build | Native mouse, keyboard, capture, window, and process paths; bounded process- or HWND-targeted semantic inspection through Windows UI Automation |
| Windows | `CGO_ENABLED=0` | Pure-Go capture/display bounds, real Win32 DPI scale and pixel-at-pointer queries, foreground-layout-aware `SendInput` keyboard/text plus clipboard paste, complete pointer input, Win32 window title/PID/handle/geometry/state/control operations, and bounded Windows UI Automation semantic inspection with explicit errors |
| Linux/X11 | CGO-enabled default build | X11/XTest input, capture, window, and process paths; bounded process-targeted semantic inspection through an already-active AT-SPI2 bus |
| Linux/X11 | `CGO_ENABLED=0` | Pure-Go X11 capture/bounds, XTEST input, window title/PID/handle/geometry/state/control through X11/EWMH, and AT-SPI2 semantic inspection; horizontal scroll and window mutations without a consistent EWMH window manager are explicitly unsupported |
| Linux/Wayland | CGO with `-tags wayland`; add `pipewire` for persistent ScreenCast frames | Native wlroots capture/input where compositor protocols exist, one-shot Screenshot fallback, reusable ScreenCast/PipeWire capture, explicit RemoteDesktop portal sessions, capability-aware window support, and process-targeted AT-SPI2 semantic inspection |
| Linux/Wayland | `CGO_ENABLED=0` | Screenshot portal capture without implicit Xwayland, bounded native logical output enumeration without consent UI, explicit RemoteDesktop portal sessions for supported input, and process-targeted AT-SPI2 semantic inspection |

“Implemented” is not automatically a stable support claim. The
[Runtime Compatibility Matrix v1](docs/compatibility/runtime-v1.md) splits each
bounded scope into `supported` or `implemented / evidence pending` and maps
every supported row to exact release checks. In particular, permission-granted
macOS capture/input/window/semantic operations are outside the stable supported scope.
Their promotion is tracked by the externally blocked
[LAB-69](https://linear.app/riotbox/issue/LAB-69/add-permission-granted-self-owned-macos-runtime-evidence)
and requires sanitized evidence from an isolated permission-granted runtime;
LAB-69 does not block the stable release.

Wayland compositors intentionally restrict global automation. GNOME and KDE can
use consent-aware Screenshot and RemoteDesktop portal paths. The explicit
RemoteDesktop session client is available under `input/portal`. After explicit
consent through `StartRemoteDesktopInput`, supported high-level input APIs use
that session when native virtual input is unavailable; RobotGo never opens the
dialog implicitly. Native pointer and keyboard automation requires the
compositor to expose the corresponding virtual-input protocols. See
[Wayland status](docs/wayland-tasks.md) for the detailed matrix and open work.
Persistent capture runtime evidence is tracked separately in the
[Wayland capture compatibility matrix](docs/compatibility/wayland-capture.md).

## Pure-Go macOS input and windows

With `CGO_ENABLED=0`, macOS keyboard and pointer automation use Quartz events directly
through runtime-loaded system frameworks. `MouseReady`, `KeyboardReady`, and
`GetRuntimeCapabilities` use the same non-prompting
Accessibility preflight: if
access is missing, they return/report `ErrPermissionDenied` with the relevant
System Settings location. RobotGo never opens the consent dialog implicitly.
The APIs described below are implemented and remain available, but operations
that require an Accessibility grant are not part of the stable supported scope.
Promotion requires the isolated runtime evidence tracked by LAB-69.

Keyboard support includes key taps, combinations, ownership-checked persistent
key states, optional process targeting, exact UTF-16 text (including non-BMP
characters), delays, and clipboard-assisted paste. Printable `KeyTap` values
use physical macOS ANSI key positions for shortcut compatibility; use
`TypeStrE` when exact layout-independent text is required. The documented
[media and brightness keys](docs/keys.md#pure-go-macos-media-keys) use
system-wide events, not physical Quartz keycodes. They do not support
process targeting or chord modifiers. Unmapped keys such as F21–F24 return
`ErrNotSupported`.

Pointer support includes absolute and relative movement, bounded smooth movement,
drag, single/double click, owned button toggles, horizontal/vertical pixel
scrolling, and global pointer location. Persistent holds are ownership-checked;
`CloseMainDisplayE` releases RobotGo-owned keys and buttons before unloading
the native frameworks.

Pure-Go macOS window support uses a non-prompting Accessibility preflight and
stable `CGWindowID` handles. It supports active/PID/handle resolution, title,
AX frame bounds, activation, minimize/restore and minimized-state queries, plus
graceful close through the window's Accessibility close button. macOS does not
expose a reliable cross-application client rectangle, so `GetClient` returns the
same AX frame as `GetBounds`. Maximized and global topmost state have no stable
equivalent and return `ErrNotSupported` explicitly. Call `CloseMainDisplayE` to
release both input and window framework references deterministically. The
CGWindowID-to-Accessibility mapping uses the same runtime-resolved macOS bridge
as the native backend; if that bridge is absent, capability probing reports the
backend as unsupported instead of degrading silently.

On Windows and Linux/X11 Pure-Go window backends, `CloseWindowKill` resolves the
window's actual owner, captures its process identity, acquires a stable process
reference, verifies that the reference still represents that identity, and
revalidates window ownership before requesting the graceful close. Windows
retains one creation-time-verified process handle; Linux verifies the exact
`/proc/<pid>` instance around `pidfd_open` and retains that `pidfd` through the
bounded 1.5-second wait and optional force-kill. Owner/identity changes, failed
probes, and pre-bind exits abort without a destructive fallback. macOS still
performs the graceful close, but returns `ErrNotSupported` if the process
remains alive because macOS offers no equivalent stable process handle for a
safe fallback.

```go
if err := robotgo.KeyboardReady(); err != nil {
	log.Fatal(err)
}
if err := robotgo.KeyTap("c", "cmd"); err != nil {
	log.Fatal(err)
}
if err := robotgo.TypeStrE("Grüße 👋"); err != nil {
	log.Fatal(err)
}
```

See [`examples/purego_macos_input`](examples/purego_macos_input) and
[`examples/purego_macos_pointer`](examples/purego_macos_pointer).

## Requirements

- Go 1.26.11 or newer. Development and CI use Go 1.27.5, as declared in [`go.mod`](go.mod).
- A CGO-compatible C toolchain for the full native desktop-automation feature
  set. The supported Pure-Go subsets in the table above work without a C
  compiler; unavailable operations fail explicitly.
- Platform development libraries for the selected backend.

### macOS

Install Go and the Xcode command-line tools:

```bash
xcode-select --install
```

Grant Accessibility and Screen Recording permissions to the application or
terminal that runs RobotGo when macOS requests them.

The CGO Quartz keyboard path preserves native modifier event types. On a
Command, Option, Control, or Shift release, the supplied modifiers are the
remaining mask, including an empty mask on final release. Sources for physical
keys and Unicode text set their local-event suppression interval to zero.

### Windows

Install Go and a CGO-compatible compiler such as LLVM-MinGW or MinGW-w64. The
compiler must be available on `PATH` when `go build` runs.

### Linux

The default Linux build targets X11 and requires X11/XTest development files.
On Debian/Ubuntu:

```bash
sudo apt update
sudo apt install build-essential pkg-config libx11-dev libxtst-dev
```

For the native Wayland build, install the Wayland, xkbcommon, GBM, and DRM
development files as well:

```bash
sudo apt install libwayland-dev libxkbcommon-dev wayland-protocols libgbm-dev libdrm-dev
```

Persistent ScreenCast frame capture additionally needs PipeWire development
files and the `pipewire` build tag:

```bash
sudo apt install libpipewire-0.3-dev
go build -tags "wayland pipewire" ./...
```

On non-FHS systems where PipeWire headers and libraries are outside the default
compiler paths, derive them from pkg-config before building:

```bash
export CGO_CFLAGS="$(pkg-config --cflags-only-I libpipewire-0.3)"
export CGO_LDFLAGS="$(pkg-config --libs libpipewire-0.3)"
go build -tags "wayland pipewire" ./...
```

Package names differ on other distributions. Optional runtime integrations:

- `xdg-desktop-portal` plus the matching desktop backend provides screenshot
  fallback and consent-aware RemoteDesktop input sessions.
- `wl-clipboard` provides native clipboard access when `WAYLAND_DISPLAY` is
  set; both `wl-copy` and `wl-paste` are required. Writes require version 2.3.0
  or newer for cancellation-safe private temporary-file cleanup. `xsel` or
  `xclip` provides clipboard access outside Wayland sessions.
- `wayland-info` can provide a bounds fallback when native output geometry is
  unavailable.
- `wlrctl`, `swaymsg`, or `hyprctl` enables the compositor-specific window
  operations documented in the [Wayland status](docs/wayland-tasks.md).
- `zenity` or `kdialog` enables native-style alert dialogs on Linux.
- Tesseract is required only for the optional OCR helpers. The default helper
  invokes the `tesseract` command; `-tags ocr` selects the in-process Gosseract
  backend and additionally requires Tesseract and Leptonica development files.

`libpng` is not a direct RobotGo build requirement; PNG/JPEG image handling is
implemented through Go image packages in the current module.

## Installation

Add this fork to a Go module with:

```bash
go get go.izoone.com/robotgo@v1.0.5
```

Use the explicit stable version to keep builds reproducible even when module
proxies lag or later releases become available. Available versions are listed
on the [public download page](https://get.izoone.com/robotgo/).

Import it with the same module path:

```go
import "go.izoone.com/robotgo"
```

Do not mix this import with `github.com/go-vgo/robotgo`; Go treats them as
different modules.

## Quick start

Prefer error-returning APIs in automation that must detect unsupported backends
or runtime failures:

```go
package main

import (
	"fmt"
	"log"

	"go.izoone.com/robotgo"
)

func main() {
	if err := robotgo.MoveE(100, 200); err != nil {
		log.Printf("move unavailable: %v", err)
	}
	if err := robotgo.ClickE("left"); err != nil {
		log.Printf("click unavailable: %v", err)
	}

	bit, err := robotgo.CaptureScreen(0, 0, 320, 200)
	if err != nil {
		log.Fatal(err)
	}
	defer robotgo.FreeBitmap(bit)

	fmt.Println("capture backend:", robotgo.LastBackend())
}
```

Legacy APIs remain available for source compatibility. Their signatures may be
unable to report all backend failures, so new reliability-sensitive code should
use variants such as `MoveE`, `MoveRelativeE`, `ClickE`, `ScrollE`, `LocationE`,
`TypeStrE`, `UnicodeTypeE`, `AlertE`, and the error-returning window APIs.
In Pure-Go builds on macOS and Windows, `AlertE(title, message, ok, cancel)`
returns `true, nil` for the default button, `false, nil` for rejection and a
non-nil error for backend failure. Omit `cancel` for a one-button dialog.
macOS uses custom labels; it shows an AppKit modal when called on a running
app's main thread, and a Core Foundation notification for other callers.
Windows uses its localized stock OK/Cancel captions. An OK-only Windows
message box can also return OK when dismissed with Escape; supply a cancel
label whenever a distinct rejection is needed. Used dialog strings
must be valid UTF-8 without NUL; the API does not silently truncate them.
On Linux, `AlertE` tries `zenity`, `kdialog`, and `xmessage` before using
`notify-send` for an OK-only informational alert. A cancel-capable alert never
silently degrades to a non-interactive notification; missing or failed backends
are returned explicitly. Legacy `Alert` keeps its bool-only signature.
The `xmessage` backend treats button labels and message text as literal data,
including punctuation and messages beginning with `-`.
Dialog interaction has no automatic timeout; inherited command I/O cleanup is
bounded only after the helper exits.
Context-backed OCR, clipboard, Wayland probe, and compositor command paths also
bound inherited process I/O cleanup. On Unix, cancellation terminates the
one-shot backend's process group so a descendant cannot keep an API call stuck
indefinitely past its documented timeout.
`KeyTap` and `KeyToggle` model keys rather than portable text entry. A selected
backend may support a single non-ASCII rune directly (the RemoteDesktop portal
and Pure-Go X11 do), while another native keymap can return `ErrNotSupported`.
Use `TypeStrE` or `UnicodeTypeE` when the intent is text input.

On a supported backend, use `MoveClickE` when a click must not follow a failed
move. The older `MoveClick` and `MovesClick` can still click after movement
fails. `MoveSmoothE` and `MoveSmoothRelativeE` report invalid options,
unavailable backends, and movement failures instead of returning only a bool.
Native Wayland can smooth a relative delta without knowing the global cursor
position. It does not treat the last injected position as an observation.
A checked portal move-and-click needs a selected stream with known global
position and size. It refuses ambiguous or out-of-bounds targets before moving.
It sends the target again immediately before each press; the portal exposes
motion and button delivery as separate requests, so other input can intervene.
Native Wayland rejects gaps between outputs and sends the target and button
press in one virtual-pointer frame.

`DragE` acquires its own button hold on a native Wayland virtual pointer and
attempts its release even if motion fails. A portal session does not report the
seat's initial pointer position or button state, so checked drags do not start
on that path. No current backend can complete `DragSmoothE` or `MovesClickE`.
Wayland lacks the verified absolute starting position they require, and the
shared desktop backends cannot prove button ownership. There is no working
checked replacement for the two legacy smooth composites yet.
Use `errors.Is` to inspect both motion and release failures; do not
release a foreign button to recover. `ScrollSmoothE` validates the repetition
count and stops on the first failed step. `ScrollRelativeE` preserves the
existing distinction: Pure-Go and native Wayland forward wheel deltas; other
CGO backends add the observed cursor position. For direct wheel deltas
regardless of build, use `ScrollE`.

On shared X11, Windows, and macOS desktops, the new checked drag and
move-and-click methods return `ErrNotSupported` before moving or pressing a
button. The shared input stream cannot prove that a later release belongs
to RobotGo's press. X11 also refuses the two new checked scroll composites
because XTEST implements wheel input as button pairs. Existing input APIs
and standalone checked motion remain available. Native Windows and macOS
scrolling uses dedicated wheel events and is not affected.

CGO macOS and Windows text input preserves supplementary Unicode characters
using UTF-16 surrogate pairs. macOS event creation and Windows event/message
submission failures are returned by the checked APIs. Windows keeps failed
Unicode key releases owned after a partial `SendInput`; later Unicode input or
`CloseMainDisplayE` retries them before sending new text. Existing macOS PID
and Windows PID/HWND text targeting remain available; an unresolved Windows
target fails instead of posting to RobotGo's own queue. Successful submission
does not confirm that the target application processed the text.

Native CGO macOS PID-targeted keyboard and window calls reject negative or
out-of-range process IDs before conversion to native arguments; process IDs
must fit signed 32-bit `pid_t`. Keyboard PID `0` still selects global input.
The legacy window PID paths continue to interpret targets as PIDs even when
the optional handle flag is supplied. `SetHandle` instead takes an unsigned
32-bit `CGWindowID`, with `0` resetting the selection; invalid values leave
the selection unchanged. Checked keyboard APIs return `ErrInvalidPID`, checked
window queries/activation report their existing failure errors, and legacy
no-error window selectors return without native side effects.

On native Linux, native Windows, and RemoteDesktop portal paths, stateful
`KeyDown`/`KeyUp` pairs are backend- and session-affine; pointer holds provide
the same contract where supported. Equivalent key aliases such as
`esc`/`escape` match the same hold. A duplicate Down, an Up without a
successful RobotGo-owned Down, or an Up after its portal session was replaced
returns `ErrInputOwnership` without sending input on another backend. Native
Windows records the exact successfully dispatched key prefix, so partial
failure cleanup releases only RobotGo-owned state and retains failed releases
for retry. Shared physical keys such as
Ctrl in simultaneously held Ctrl+C and Ctrl+V chords are reference-counted and
released only after their final owner. Windows key taps use the same ledger, so
they neither release a modifier held by another RobotGo operation nor lose a
retryable failed release. Tapping an already held physical main key fails with
`ErrInputOwnership` instead of creating ambiguous ownership or reporting a tap
without an observable main-key transition. Native Windows process-targeted
`KeyTap` and `KeyToggle` calls fail closed with `ErrNotSupported`: Win32 cannot
atomically bind a foreign-window generation check to `PostMessageW`, so a
destroyed same-PID window could otherwise be replaced between validation and
dispatch. The agent therefore reports `keyboard.chord` as unsupported on both
native and Pure-Go Windows until a cooperative target backend can provide that
atomic contract. Callers can distinguish the ownership and support contracts
with `errors.Is`. Closing or retargeting the native Linux backend releases
RobotGo-owned state; closing a portal session delegates that release to the
compositor.

Native CGO macOS and Windows pointer holds are also process-owned. Concurrent
package-level holds, clicks, and agent drags cannot claim the same button; a
rejected agent claim never releases the pre-existing hold. `CloseMainDisplayE`
remains the explicit process-wide cleanup boundary and retries native hold or
click releases that could not be confirmed. `ClickE` and `ClickImmediateE`
identify that retryable state with `ErrInputReleasePending`; agent sessions
block further actions and retry their retained click release during `Close`.

Low-level helpers whose signatures directly expose `C.*` types remain CGO-only.
Portable callers should use `Bitmap`, `CHex`, `Handle`, the error-returning APIs,
and the high-level capture, input, and window functions instead.

For concurrent programs, change process-wide legacy defaults atomically with
`GetRuntimeConfig` and `SetRuntimeConfig`. Direct assignments to `MouseSleep`,
`KeySleep`, `DisplayID`, `NotPid`, and `Scale` remain compatible for startup
configuration but must not race with active operations.

When converting caller-provided raw pixels, create an owned value with
`NewBitmap`. Conversion variants such as `ToRGBAGoE`, `ToCBitmapE`,
`ImgToCBitmapE`, and `ByteToCBitmapE` validate dimensions, layout, buffer size,
and decode errors; their legacy counterparts remain available for compatibility.

Potentially blocking helpers have context-aware variants: `ReadAllContext` and
`WriteAllContext` also select the regular or primary Unix clipboard explicitly;
`GetTextContext` and `GetTextImgContext` bound command-backed OCR execution and
temporary-file cleanup. With `-tags ocr`, cancellation is observed before and
after the synchronous in-process Tesseract call; that native call cannot itself
be interrupted.

Windows clipboard reads validate allocation-bounded, terminated UTF-16. Writes
reject embedded NUL before changing the clipboard and prepare storage before
clearing prior content; cancellation is checked before publication. Cleanup
errors are returned, and an unavailable text format remains an error rather
than a successful empty string. See [clipboard details](clipboard/README.md).

On macOS, `pbcopy` and `pbpaste` use UTF-8 even when the calling process has
no UTF-8 locale. The calling process's environment is unchanged.

Unix clipboard helpers are selected at package initialization. In a Wayland
session, clipboard access uses native `wl-copy`/`wl-paste`, including when
`DISPLAY` is unset; a missing helper, unsupported primary selection, or failed
native operation returns an error without retrying through X11 or a different
selection. Outside Wayland, the existing Xclip-then-Xsel selection remains.
Text is passed through stdin, newline bytes are preserved, and every write
checks the helper version before transferring text. Each copy uses a private
temporary directory that is removed on success, failure, or cancellation;
older or unrecognized copy helpers are rejected before receiving text.
A successful write intentionally leaves wl-copy's background selection owner
running with open, unlinked storage until ownership ends. Canceling that
completed call does not revoke the selection. Legacy `ReadAll`/`WriteAll` calls
retain their five-second timeout; context variants honor the caller's context,
with version probing additionally capped at five seconds. See the opt-in
[clipboard example](examples/clipboard/main.go) for regular/primary usage.

## Linux display backends

### X11

The normal Linux build uses the X11 backend:

```bash
go build ./...
```

RobotGo normally detects an X11 session through `DISPLAY` and requires an
accessible X server. Native CGO builds may instead select an explicit target
with `SetXDisplayName`, even when both display-server environment variables are
empty. `DetectDisplayServer` remains an environment-only observation; runtime
backend information and capabilities report the explicitly selected X11
target. A Wayland environment remains authoritative, so RobotGo does not route
a Wayland-primary operation through X11 merely because Xwayland is present.
CGO binaries compiled with `-tags wayland` retain the XGB/Xinerama `Capture`,
`CaptureImg`, and bounds compatibility paths when run in a real X11 session.
`CaptureImgNative` provides an explicit portal-free capture boundary: it uses
the session's native backend and returns an error instead of opening or reusing
a desktop portal. On Wayland it attempts compositor screencopy only.

Linux/X11 also supports capture, bounds, and input without a C compiler or X11
development headers:

```bash
CGO_ENABLED=0 go build ./...
```

The input backend requires a reachable X server with XTEST 2.2 or newer. It
supports the high-level mouse/keyboard error APIs, text and Unicode, smooth
movement/drag, scroll, pointer location, and live
`KeyboardReady`/`MouseReady` probes. Pure-Go X11 scroll calls are bounded to
1,000 steps per axis. XTEST input is global; process-target (`pid`) arguments
are rejected explicitly.
Single-character keys are tap-only; persistent key state requires a named key.
Persistent pointer-button toggles are limited to core X11 buttons 1–5. Pure-Go
X11 supports vertical `ScrollE`; horizontal scrolling returns
`ErrNotSupported` because core XTEST button 6/7 state is not observable safely.
`GetRuntimeCapabilities` reports the selected `pure-go-x11` backend.
Key taps without an unambiguous active mapping and text use a bounded pool of
originally unmapped X11 keycodes so delayed XKB clients still decode input
correctly. If one connection exhausts that server-dependent pool of distinct
symbols, the operation fails before injecting more input. Call
`CloseMainDisplayE` only after targets have processed all prior keyboard input
to restore the mappings, verify cleanup, and reset the pool. Place that call in
a scope whose lifetime includes any delayed target processing.

These mappings are server-global, so the Pure-Go backend owns its X11
connection in a separate, re-executed guardian process. If the application
process exits unexpectedly or receives `SIGKILL`, control-socket EOF makes the
guardian run a bounded, conditional cleanup: it releases RobotGo-owned
keys/buttons, allows up to two seconds for already delivered text events, and
restores a scratch before-image only while the current mapping still exactly
matches RobotGo's recorded final image and that keycode is neither pressed nor
a modifier. A different final image is treated as another client's state and
is preserved. X11 cannot reveal an ABA change where another client changes a
mapping and later puts back the exact same image, so that case is inherently
indistinguishable from RobotGo's ownership.

Guardian startup requires Linux procfs to expose `/proc/self/exe` and the
sandbox/service policy to permit re-executing the current program and using
Linux abstract Unix sockets. The parent accepts only the authenticated socket
peer whose kernel credentials match the helper it started; no control file
descriptor is inherited through the re-exec initialization phase. Re-exec can
still repeat dependency initializers that run before RobotGo's guardian
initializer. Those initializers must not block or terminate the helper; if they
prevent its authenticated handshake, startup fails before an X11 input
connection is exposed. Failure is explicit, the failed helper is reaped, and
there is no silent in-process X11 fallback. Crash cleanup also requires the
guardian and X server to remain alive and responsive. A
simultaneous guardian/container/host kill, X-server loss, or an X11 transport
that remains blocked beyond the cleanup deadline cannot be restored
synchronously. Request dispatch and cleanup are deadline-bounded; on a blocked
transport the guardian initiates connection close and exits, while the parent
kills and reaps a helper that misses its final exit deadline.

Explicit `CloseMainDisplayE` remains the deterministic path because it reports
actionable cleanup/transport errors and lets callers choose when even
arbitrarily delayed target clients have finished processing input. A foreign
mapping replacement is deliberately relinquished without being reported as a
cleanup failure because overwriting it would be unsafe. A later RobotGo
operation reconnects lazily. In a Wayland-primary session the backend remains
disabled, even when `DISPLAY` points to Xwayland.
If cleanup reports that a scratch keycode is pressed or became a modifier,
release or restore that external state and retry `CloseMainDisplayE`.

The same non-CGO X11 build provides active-window and PID/handle resolution,
title lookup, client and frame geometry, activation, minimize/maximize state,
topmost state, and graceful close. Read-only operations require an accessible
X server. Mutations additionally require a consistent EWMH window-manager
identity that advertises the requested operation and fail with
`ErrNotSupported` when either condition is absent;
RobotGo does not send an optimistic request to an absent or non-advertising
manager. EWMH operations remain asynchronous window-manager requests.
Restoring a minimized window requests activation, matching EWMH semantics.
Window properties are treated as untrusted server data: malformed values are
rejected, and invalid frame extents fall back to client geometry. Each
operation closes its short-lived X11 connection deterministically.

RobotGo briefly grabs the X server around mapping/state checks and composite
synthetic events so another X client cannot race those transactions. Core X11
cannot attribute simultaneous physical input, or another press while RobotGo
intentionally holds a key/button; state ownership in those cases remains
best-effort. Avoid mixing automation with concurrent human or synthetic input.

The native CGO X11 path never installs temporary server-global key mappings.
It types printable ASCII represented by the active keymap and preflights the
complete string before the first event, so an unmapped later character cannot
leave partial text or a held modifier. `UnicodeTypeE` follows the same
fail-closed rule for non-ASCII code points. Compound input never releases a
main key or modifier that was already held outside RobotGo. Active Shift,
Level3/Level5, and lock state is preserved and reused only when it produces the
requested character exactly; conflicting shortcut state fails before mutation.
Persistent native `KeyUp` must match a successful RobotGo `KeyDown`, and only
RobotGo-owned keycodes are released. Use the Pure-Go X11 build when full Unicode
text and its explicit scratch-mapping lifecycle are required. Native
`KeyboardReady`/`MouseReady` also verify a live XTEST 2.2 connection. Xlib
operations share a locked configured-display lifecycle; separate XGB resolver
connections use the same configured target and close deterministically.

Error-returning window APIs no longer report success for native operations that
have no implementation. In particular, the native CGO X11
minimize/maximize path returns `ErrNotSupported` instead of silently doing
nothing; the Pure-Go EWMH path described above implements those operations.
Native `GetTitleE` also returns an explicit error when a title is empty or
cannot be retrieved.
`GetTitleE` retains RobotGo's historical variadic `TreatAsHandle` behavior.
Use `GetTitleTargetE(target, isHandle)` when the target kind must be explicit
and independent of that process-global legacy setting.

### Wayland

Build the native Wayland paths explicitly:

```bash
go build -tags wayland ./...
```

This is a Wayland-targeted build, not a dual X11/Wayland window backend. In a
pure X11 session it reports Window and Hook capabilities as unavailable;
error-returning window operations return `ErrNotSupported`. Use the default
Linux build for an X11 session.

Wayland display bounds use logical compositor coordinates in both native and
Pure-Go builds. `GetScreenRect()` and `GetScreenRect(-1)` return the aggregate
desktop rectangle, including a negative origin. `GetScreenSize()` returns the
selected primary output size. Non-negative indices select individual outputs
in deterministic order:
the output containing logical `(0,0)` is index `0`, followed by top-to-bottom,
left-to-right geometry order. `DisplaysNum()` queries Wayland directly, while
`GetMainId()` returns the resulting primary index `0`; neither requires
Xwayland. An out-of-range index returns a zero rectangle; it never silently
falls back to the aggregate desktop. Native
`xdg-output` logical geometry takes precedence, preserving fractional scale;
the core-output fallback applies integer scale and all eight transforms. The
Pure-Go query is read-only, bounded, closes its Unix connection after every
atomic snapshot, and never opens a portal consent dialog.
The hosted GNOME/KDE bounds workflow validates this same public contract on an
exact two-monitor topology in both native-CGO and Pure-Go builds. Its test
process has `DISPLAY` unset and performs no capture or input, so output
enumeration needs neither Xwayland nor portal consent.
Native `zwlr_virtual_pointer_v1` absolute moves use the same aggregate logical
origin, so displays positioned left of or above the primary output do not wrap
negative global coordinates into the protocol's unsigned absolute frame.

Display geometry and window geometry are separate contracts. Use
`GetScreenRectE`/`GetDisplayBoundsE` for outputs and the desktop. Use
`GetBoundsE`/`GetClientE` for a window:

```go
x, y, width, height, err := robotgo.GetBoundsE(0) // active Wayland window
```

Sway exposes active-window compositor-node and client geometry. Hyprland exposes
the active compositor-reported window box, but not a trustworthy client/frame
distinction.
PID/handle-specific Wayland geometry, generic wlroots, GNOME/KDE, and Wayland
core return explicit `ErrNotSupported` until a selected compositor backend can
prove the requested semantics. The legacy `GetBounds` and `GetClient` wrappers
return zero geometry on those errors; they never substitute aggregate desktop
bounds. Native and Pure-Go X11, macOS, and Windows callers can pass `-pid` or
`-handle` to the read-only
[`window_geometry`](examples/window_geometry/main.go) example.

Capture selection is:

1. Native `wlr-screencopy` using DMA-BUF when supported.
2. Native `wl_shm` when DMA-BUF is unavailable or unsuitable.
3. An already authorized persistent ScreenCast/PipeWire session, when one was
   explicitly started.
4. The freedesktop Screenshot portal when native capture fails and portal use
   is allowed.

Native screencopy converts ARGB/XRGB and ABGR/XBGR buffers into RobotGo's BGRA
bitmap layout for both `wl_shm` and DMA-BUF, whose protocol format identifiers
are intentionally handled separately. Compositor-marked `YInvert` buffers
are normalized after logical crop mapping, preserving top-to-bottom image
coordinates. An unknown format returns
`ErrWaylandPixelFormat`, so callers receive an explicit error and the normal
safe fallback policy can continue instead of returning color-corrupted pixels.
Native capture validates dimensions, row stride and allocation bounds before
using compositor or GBM metadata. Invalid selected buffers fail explicitly;
the existing fallback policy is unchanged. SHM mappings retain their actual
length for cleanup, and unselected buffer offers cannot overwrite ownership.

The portal may prompt the user. Native screencopy and virtual input are most
useful on wlroots compositors; availability is probed at runtime rather than
inferred from environment variables alone.

Native Wayland and high-level portal scrolling follow the public direction
contract: positive horizontal steps mean left and positive vertical steps
mean up. Low-level portal protocol-axis APIs retain their protocol semantics.

For repeated GNOME/KDE capture, build with `-tags pipewire`, explicitly open
one consent session, then read as many frames as required without creating a
new portal request per frame:

```go
ctx := context.Background()
err := robotgo.StartScreenCastCapture(ctx, robotgo.ScreenCastCaptureOptions{
	Sources: robotgo.ScreenCastSourceMonitor,
	Cursor:  robotgo.ScreenCastCursorEmbedded,
	Persist: robotgo.ScreenCastPersistApp,
})
if err != nil {
	log.Fatal(err)
}
defer robotgo.CloseScreenCastCapture()

frame, err := robotgo.CaptureScreenCast(ctx) // image.Image
```

`CaptureScreenCast(ctx, x, y, width, height)` crops in logical compositor
coordinates and maps fractional stream scaling to physical pixels. Some
compositors suppress unchanged PipeWire frames; after one short poll, repeated
capture then returns an owned copy of the most recently delivered frame instead
of timing out on a static desktop.
`CaptureScreenCastDisplay(ctx, displayID, x, y, width, height)` additionally
requires the active selected stream to be an unambiguous monitor geometry match
for that display and fails closed before reading a frame otherwise. Agent
capture uses this display-bound variant so an allow-listed display cannot expose
pixels from a different monitor, window, or virtual stream.
`ScreenCastCaptureStreams` exposes selected stream geometry and PipeWire
metadata; `ScreenCastCaptureRestoreToken` returns the newest single-use restore
token. Keep restore tokens private and replace the stored token after every
restored session. `CaptureScreen` continues to prefer native screencopy, then
reuses an active ScreenCast session on native failure. Use
`ROBOTGO_WAYLAND_BACKEND=screencast` only when the persistent session should be
mandatory.

The image capture backend supports hidden and embedded cursor modes. Raw cursor
metadata remains available to lower-level `OpenScreenCast` consumers, but
`OpenPipeWireCapture` rejects that mode explicitly because its `image.Image`
result cannot represent separate cursor metadata. Starting a capture waits for
the PipeWire stream to reach a usable state. While the session remains open,
each incoming buffer becomes the owned latest RGBA frame so an update between
two capture calls is not lost. Damage-driven streams that emit no buffer for an
unchanged desktop require no additional conversion.

For explicit GNOME/KDE portal input, probe support without prompting and then
call `StartRemoteDesktopInput` with the required device mask. While that session
is active, relative movement, buttons/clicks, scrolling, key taps/toggles, text,
and Unicode can fall back to it when native input is unavailable. Native
Wayland `TypeStrE` preflights the complete rune sequence and injects supported
text exactly. If a rune is absent from the active keymap, it produces zero
native input and safely uses an active keyboard-granted RemoteDesktop session;
without one it returns `ErrNotSupported`. Runtime seat removal or keyboard
capability changes are processed without blocking and reconnect to the next
deterministic capable seat. The lower-level `input/portal` package additionally
exposes relative pointer motion, smooth and discrete axes, pointer buttons, and
keycode/keysym events.
`StartRemoteDesktopInputWithOptions` can attach monitor/window/virtual
ScreenCast sources to the same consent session. Selected stream position and
logical size then let `MoveE` map global coordinates to absolute portal input;
touch down/motion/up is available when the portal grants touchscreen access.
Stream metadata includes the node ID, optional mapping ID and PipeWire serial,
and a persistence restore token without exposing that token through
diagnostics. Restore tokens are single-use: store them securely, pass the latest
value as `RemoteDesktopInputOptions.RestoreToken`, and replace it with the token
returned by the restored session. For multiple streams, the optional `displayId`
argument to `MoveE` selects the stream by its returned slice index; without it,
RobotGo uses logical stream positions. The session must be closed
deterministically.

RemoteDesktop keyboard and relative-pointer capability remains available when
only the optional ScreenCast probe is degraded. In that case `Probe` returns the
usable partial capability together with the ScreenCast error. Inspect
`Capability.ScreenCastIssue` or `RemoteDesktopInputStatus.ScreenCastReason`
before relying on absolute input, touch, or stream metadata.
Consent diagnostics distinguish `not-requested`, `granted`, `closed`,
`cancelled`, `timed-out`, `denied`, `failed`, and `unavailable`. A timeout means
the caller's consent deadline elapsed; it does not imply that the portal itself
is unavailable.

Successful portal-backed `MoveE`, `MoveRelativeE`, `ClickE`, and `ScrollE`
honor the same `MouseSleep` and scroll-delay behavior in CGO and non-CGO builds.

The example defaults to probe-only mode:

```bash
go run ./examples/remote_desktop_input
go run ./examples/remote_desktop_input -connect
go run ./examples/remote_desktop_input -connect -screen
# Read the example before using the opt-in input demo:
go run ./examples/remote_desktop_input -demo -screen
go run ./examples/remote_desktop_input -demo -touch
```

Useful capture controls:

| Variable | Values/effect |
|---|---|
| `ROBOTGO_WAYLAND_BACKEND` | `auto`, `dmabuf`, `wl_shm`, `screencast`, or `portal` |
| `ROBOTGO_FORCE_PORTAL=1` | Force screenshot portal capture |
| `ROBOTGO_DISABLE_PORTAL=1` | Disable portal prompts and fallback |
| `ROBOTGO_CAPTURE_DEBUG=1` | Log backend selection and fallback decisions |

`LastBackend` reports the backend used by the latest capture. Long-running
Wayland applications can call `CloseWaylandInputE` to cancel portal input and
release their virtual input devices. It reports cleanup errors. If a button
release is still pending, retry cleanup on the retained device. After successful
cleanup, later input calls reconnect lazily.

Successful non-CGO capture reports `BackendX11` on supported X11 systems,
`BackendPortal` on Linux/Wayland, and `BackendPureGo` on other supported
Pure-Go platforms.

On Linux Wayland, `LocationE()` can read the active Hyprland compositor's
signed global **logical** coordinates, in both CGO and Pure-Go builds.
It checks that the display and the instance request socket under the private
`XDG_RUNTIME_DIR` have the same user and compositor PID. Other compositors,
unverifiable endpoints (including inherited `WAYLAND_SOCKET` descriptors),
and malformed replies return an error matching `ErrNotSupported`. The query
does not move the pointer, use cached input, or open a portal or X11 display.
See [the one-shot example](examples/hyprland_location/main.go).
These coordinates are not capture pixel offsets: output origins, scales and
transforms may differ from the captured image. On Wayland, `GetLocationColor`
returns `ErrNotSupported` without capturing or requesting portal consent, even
when `LocationE` succeeds. Explicit pixel and capture APIs are unchanged.
If the environment indicates a Wayland session but the CGO input backend
selects X11, `MoveSmoothRelative` and `ScrollRelative` send no input:
the observed and target coordinate systems cannot be matched.

Global foreign-window control is not universally available in Wayland core;
unsupported window operations return `ErrNotSupported`. Sway, Hyprland,
and some wlroots environments have partial
window support through compositor-specific tools; inspect capabilities instead
of assuming parity with X11. Hyprland window mutations query
`hyprctl status -j` and select the active `hyprlang` or Lua dispatcher syntax;
older Hyprland versions without the status request keep the legacy path.
Transport failures and successful but malformed/unknown provider responses
fail before mutation.
All Sway, Hyprland, and generic wlroots window-helper commands use the same
bounded process-group runner. A stalled helper and its descendants are
terminated, inherited command I/O has a bounded cleanup window, and callers of
error-returning APIs can inspect `context.DeadlineExceeded` or
`exec.ErrWaitDelay` through `errors.Is`.

Use `GetActiveE`, `GetPidE`, `GetActiveAppIDE`, and `GetActiveWindowIdentityE`
when active-window identity matters. The legacy
`GetActive` and `GetPid` wrappers remain source-compatible
but return zero when identity is unavailable. On Sway and Hyprland, `GetPidE`
validates the positive PID reported by the compositor. `GetActiveAppIDE` and
`GetActiveWindowIdentityE` return the active window's application identifier
(and single-snapshot title) on Sway (Wayland `app_id` or XWayland
`window_properties.class`), Hyprland (`class`), and X11 (`WM_CLASS`) in both
CGO and Pure-Go builds, and return `ErrNotSupported` where unavailable (GNOME,
KDE, `wlroots-generic`, macOS, Windows). `GetActiveE` remains explicitly
unsupported on Wayland because these compositors do not expose a stable,
portable foreign window handle; RobotGo does not invent one. Wayland core and
generic wlroots also return `ErrNotSupported` for active PID lookup without a
trustworthy identity source.
`ResolveWindowHandleE(pid)` resolves and validates one exact native window;
passing a second argument treats the first value as a handle and validates it.
This is useful when title validation and a later mutation must address the same
window rather than resolving a PID twice. It is unavailable on Wayland and the
legacy native macOS CGO backend; Pure-Go macOS exposes a stable `CGWindowID`.
`GetTitleTargetE(target, isHandle)` provides the matching explicit title query
without inheriting the legacy `TreatAsHandle` default.

Pure-Go Windows builds provide window introspection and control through Win32:
active handle/PID, title, outer/client bounds, activation, minimize/maximize,
topmost state, and graceful close. PID lookup prefers a visible, unowned
top-level window and falls back to another top-level window owned by the
process. Windows may deny `SetActiveE` under its foreground-activation policy;
the error is returned instead of reporting false success.

On macOS CGO builds, PID-targeted `MinWindowE` and `CloseWindowE(pid)` resolve
the application's focused window, then its main window, validating its AX role
and owning PID before mutation. In both CGO and Pure Go, PID-targeted restore
can also use the application's only AX window when the focused and main
window attributes are absent and ownership and minimized state are verified.
Ambiguous targets return an operation error. The legacy
macOS target remains a PID even with the generic handle-mode flag; selected
CGWindowID lookup and no-argument close targeting are unchanged. Maximize
remains unsupported rather than being reinterpreted as fullscreen. These
paths require Accessibility permission; permission-granted runtime evidence
remains pending under [LAB-69](https://linear.app/riotbox/issue/LAB-69).

### Runtime diagnostics

`GetRuntimeBackendInfo` is platform-neutral and reports whether the current
binary contains native CGO backends or the Pure-Go compatibility build. It does
not open portals or contact a compositor:

```go
info := robotgo.GetRuntimeBackendInfo()
fmt.Println("implementation:", info.BuildImplementation)
fmt.Println("cgo:", info.CGOEnabled)
fmt.Println("platform:", info.GOOS, info.GOARCH)
fmt.Println("display:", info.DisplayServer)
```

`GetRuntimeCapabilities` adds feature-level status. It may perform bounded
runtime probes, but never opens a consent dialog:

```go
caps := robotgo.GetRuntimeCapabilities()
fmt.Println("capture:", caps.Capture.Available, caps.Capture.Backend, caps.Capture.Reason)
fmt.Println("bounds:", caps.Bounds.Available, caps.Bounds.Backend, caps.Bounds.Reason)
fmt.Println("keyboard:", caps.Keyboard.Available, caps.Keyboard.Backend, caps.Keyboard.Reason)
fmt.Println("mouse:", caps.Mouse.Available, caps.Mouse.Backend, caps.Mouse.Reason)
fmt.Println("process:", caps.Process.Available, caps.Process.Backend)
```

`GetRuntimeDiagnostics` returns the versioned schema used by support tooling.
It adds negotiated Wayland/portal/XTEST versions, non-prompting permission
state, and remediation while excluding display addresses, restore tokens,
stream identifiers, and unrelated environment values:

```go
ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
defer cancel()
report := robotgo.GetRuntimeDiagnostics(ctx)
fmt.Println("schema:", report.SchemaVersion)
fmt.Println("protocols:", report.Protocols)
fmt.Println("permissions:", report.Permissions)
fmt.Println("remediation:", report.Remediation)
```

The published support contract is
[Runtime Compatibility Matrix v1](docs/compatibility/runtime-v1.md).

On Linux/X11 with `CGO_ENABLED=0`, capability inspection reports the selected
`pure-go-x11` keyboard and mouse backends without opening an X connection. Call
`KeyboardReady` or `MouseReady` for a live XTEST 2.2+ check before acting. A
Wayland-primary session never selects that backend merely because an Xwayland
`DISPLAY` is present.

In a `CGO_ENABLED=0` build, `Capture`, `CaptureImg`, `CaptureScreen`,
`CaptureGo`, `CaptureBitmapStr`, `GetPixelColor`, and `GetPxColor` use the
Pure-Go CoreGraphics, Windows, or X11 screenshot backend where available.
Wayland sessions use this fork's hardened screenshot portal and preserve
`ROBOTGO_DISABLE_PORTAL`; unsupported targets return `ErrNotSupported`
explicitly. Portal-provided temporary screenshot files are unlinked immediately
after an identity-verified open, including decode-error and cancellation paths,
so sensitive desktop images are not left behind. Decoding follows the capture
context and rejects symlinks, changed file identities, encoded or estimated
decoded PNG data above 512 MiB, and dimensions above 32,768 pixels per axis.
On macOS, capture returns `ErrPermissionDenied` with
remediation when Screen Recording access is absent; capability inspection
never requests that permission implicitly.

Display geometry has error-returning variants: `GetDisplayBoundsE`,
`GetScreenSizeE`, `GetScreenRectE`, and `DisplaysNumE`.
Use them when backend availability matters. A Pure-Go Wayland build queries
`wl_output` and prefers `xdg-output` logical geometry without consulting an
Xwayland `DISPLAY` or opening a consent dialog. Missing protocols, invalid
geometry, compositor stalls, and connection failures return explicit errors;
legacy counterparts retain zero-value compatibility.
CGO-enabled Linux keeps the legacy `Capture` helper and bounds on the selected
session path (native protocol or its documented Wayland fallback), so a
Wayland-primary path never falls through to X11.

In CGO-enabled macOS and Windows builds, `SysScale` returns `0` when a
display-mode/device-context query is unavailable or returns invalid widths/DPI.
Windows `ScaleX` keeps `0` as its failure sentinel. Valid scales, display-ID
selection, and the existing `ScaleF` fallback remain unchanged.
On native X11, a positive finite `Xft.dpi` overrides the display's physical
DPI. Invalid resource values leave the physical DPI in effect; if neither
source is usable, the scale is 1.

Use `CaptureImg()` with no arguments for a full-screen capture. Region capture
requires at least `x, y, width, height`; partial argument lists, non-positive
region dimensions other than the explicit `0x0` full-screen request,
coordinate overflow, and a non-zero origin combined with a
`0x0` full-screen request are rejected before a portal request is created.
Explicit regions whose 32-bit RGBA buffer would exceed 512 MiB are also
rejected before a backend allocates capture memory.
In CGO builds, `CaptureImg`, `CaptureImgNative`, and `CaptureImgNativeContext`
return a nil image and the conversion error when a native bitmap cannot be
converted. The legacy `ToImage` helper returns nil for an invalid bitmap.

On Linux, `GetPixelColor` and `GetPxColor` use the selected capture backend for
a 1x1 region. Out-of-bounds coordinates and capture failures therefore return
an error instead of being indistinguishable from a valid black pixel.

`CaptureBitmapStr` serializes the selected backend's captured pixels in the
versioned `robotgo.bitmap.v1` format. `FindBitmapStr` accepts one optional
serialized haystack and otherwise captures the screen; its result is relative
to that haystack. `FindColorCS` searches an explicit capture region and returns
absolute screen coordinates. Its optional tolerance defaults to `0.01` and
must be a finite value from `0` (exact) through `1` (any RGB color). All three
helpers preserve capture backend errors.

`GetLinuxCapabilities` reports the detected session, compositor, selected
feature backends, fallbacks, and unsupported reasons:

```go
caps := robotgo.GetLinuxCapabilities()
fmt.Println("display:", caps.DisplayServer)
fmt.Println("compositor:", caps.Compositor)
fmt.Println("capture:", caps.Capture.Backend, caps.Capture.Available, caps.Capture.Fallback)
fmt.Println("keyboard:", caps.Keyboard.Backend, caps.Keyboard.Available, caps.Keyboard.Reason)
fmt.Println("mouse:", caps.Mouse.Backend, caps.Mouse.Available, caps.Mouse.Reason)
fmt.Println("remote desktop:", caps.RemoteDesktop.Backend, caps.RemoteDesktop.Available, caps.RemoteDesktop.Reason)
fmt.Println("window:", caps.Window.Backend, caps.Window.Available, caps.Window.Reason)
```

Run the complete diagnostic example with:

```bash
go run ./examples/runtime_diagnostics
go run -tags wayland ./examples/linux_capabilities
```

### Policy-gated agent sessions

The `agent` package adds a strict Go boundary for automation agents without
changing the legacy package-level API. One process-exclusive session exposes a
versioned operation catalog, policy and confirmation gates, bounded observation,
dry-run, typed move/click/scroll/drag/text/chord/activation requests,
stale-target protection, post-action verification, privacy-safe visual
conditions, bounded semantic UI inspection, observation-bound native semantic
element actions, and sanitized
structured results. Scroll and drag are
cooperatively cancelable between events. The operation catalog reports
supported scroll axes structurally; Pure-Go X11 currently advertises only
vertical scrolling. A chord validates the allow-listed process title, passes
the same process ID into both key-down and key-up, and checks cancellation
between them. Linux and Windows chords fail closed until their keyboard
backends can atomically bind input to an allowed target. Indivisible backend
calls report preflight-only cancellation. The process-exclusive session records
every RobotGo-owned pressed key or pointer button and releases it on success,
error, cancellation, timeout, disconnect, and close. An interrupted action
that already injected input is `unverified`, not safely retryable. A cleanup failure
blocks further actions and retains the process-exclusive owner until `Close`
successfully retries the release.
Drag interpolation uses `MoveImmediateE`, so a legacy global `MouseSleep`
setting cannot extend the policy-bounded button-hold schedule.
Scroll positioning and events use `MoveImmediateE` and `ScrollImmediateE`, so
the same setting cannot delay cooperative cancellation or session expiry.
Chord key-down and key-up use `KeyToggleImmediate` for the same reason: a
legacy global `KeySleep` setting cannot silently extend the bounded key hold.
The agent also routes ordinary move, click, and text mutations through
`MoveImmediateE`, `ClickImmediateE`, and `TypeStrImmediateE`; legacy process
defaults therefore cannot extend an agent session's lifetime contract.
Direct callers of legacy RobotGo APIs remain outside this exclusivity.
Once any mutation call reaches the desktop backend, a returned error is
reported as `unverified` because the backend may have applied the input before
reporting failure. Errors proven to occur during preflight remain `failed`.
For pointer actions, `AllowedDisplayIDs` fails closed: the selected display
must be allowed and every global target coordinate must fall within its live
bounds. Scroll event/distance, drag distance/duration, buttons, shortcut keys
and canonical modifiers, action rate, and session lifetime are separately
bounded. Drag, chord, and activation always require confirmation. Window
activation accepts only an immutable allow-listed process or native handle and
resolves it to one exact native handle, revalidates the expected title on that
handle, and activates that same handle. Native macOS CGO activation fails
closed because its legacy representation cannot preserve that exact reference;
the Pure-Go macOS backend can. If geometry or identity cannot be resolved, no
mutation is injected. Unavailable mutation capabilities expose a stable
`unavailable_code` for unavailable, unsupported, or permission-denied
states, independently of their backend and fallback fields.

`Session.Observe` always returns sanitized runtime diagnostics and can optionally
capture one explicit in-memory region. `MaxObservations`, `MaxCapturePixels`,
and `AllowedDisplayIDs` bound those reads. Pixels are excluded from JSON and
audit events; `Observation.Image` returns a defensive copy, while
`Observation.Close` and `Session.Close` zero RobotGo-owned capture buffers.
The implementation also enforces hard ceilings of 16,777,216 pixels per frame;
100 attempts, 60 seconds between attempts, and five minutes independently for
capture and semantic verification; plus 1,000,000 visual queries, 100 wait
attempts, 60 seconds between wait attempts, and five minutes per wait, even
when a caller requests larger policy values.
On Wayland, agent capture uses an already-active ScreenCast stream when
available. It never opens a portal consent dialog implicitly; callers must
start consent-aware ScreenCast themselves or explicitly select native-only
capture with `ROBOTGO_DISABLE_PORTAL=1`.

`Session.FindColor` searches only a live capture already owned by an explicit
observation; it never captures the desktop implicitly. Enabling it requires
`desktop.observe` plus bounded capture and display policy so such an observation
can actually be created. `Session.WaitColor`
polls one explicit `CaptureRegion` within `MaxQueries`, `MaxObservations`,
`MaxCapturePixels`, display, attempt, interval, timeout, and confirmation
limits. Results expose match state and global logical coordinates but never
pixels, capture digests, or the target color. Every nonmatching or failed frame
is zeroed immediately. A successful wait returns an observation ID for later
conditions or action lineage; `Session.ReleaseObservation` promptly zeroes and
removes that final sensitive buffer without exposing its capture digest.

`Session.InspectUI` is the semantic-first observation boundary for unfamiliar
GUIs. It selects one immutable allow-listed process or window, revalidates its
exact title before inspection, and returns only policy-approved roles and
properties within fixed node, depth, string-byte, query, observation, minimum
query-interval, and session-lifetime limits. Element IDs are opaque and
observation-scoped; platform handles and object paths remain private. Hidden and offscreen nodes
are omitted, password/sensitive text is redacted, invalid backend identities
fail closed, and `ReleaseObservation` or session close zeroes retained backend
references. Inspection alone grants no element mutation.

`Session.ResolveUITarget` and `desktop.resolve-ui` provide a deny-by-default,
versioned TargetSpec v2 resolver on top of one retained semantic observation.
Semantic-only TargetSpec v1 inputs remain accepted with unchanged behavior.
A spec binds the original process/window kind, numeric target, and exact
policy-owned title to one exact role/name plus optional required states,
required actions, and an immediate-parent-first ancestor chain. Matching is
deterministic: identity and ancestors use exact equality, required state/action
sets use containment, and hierarchy levels are never skipped. In default
`strict` mode, exactly one match can retain the legacy opaque element ID and
defensive expectation unless policy requires a capability lease. A lease
request instead returns one opaque, session-bound authority for one target
digest, action, optional postcondition, policy window, expiry, and native
dispatch. Zero matches return
`target-not-found`; multiple matches return `ambiguous-target` with counts but
no candidate IDs. Incomplete candidate or identity data returns
`incomplete-observation`. Hidden, sensitive, and policy-excluded content may
still mark the public observation redacted/truncated without invalidating an
otherwise complete allowed candidate set. Resolution calls no native backend
and consumes no query, observation, or action quota. `adaptive` mode permits
only deterministic semantic name or ancestor-name drift above the immutable
policy threshold; every qualified candidate counts, so two plausible
candidates are always ambiguous regardless of score or tree order. `review`
returns only a non-executable, payload-free patch proposal and never dispatches
or rewrites a stored locator. In adaptive or review mode, v2 may reference at
most one OCR item and one visual proposal from the same explicit, still-live
image observation. Native accessibility candidates keep precedence. Weaker
evidence is consulted only when semantic adaptation finds no candidate; it can
score existing candidates by geometry but never creates coordinate action
authority or overrides incomplete or ambiguous semantic evidence. Policy must
allow the exact source, backend/model, analysis region, confidence threshold,
and maximum age. Each image observation retains at most the 16 most recent
analysis-evidence results; an older opaque evidence ID becomes stale after
eviction. Redacted, downscaled, sanitized, truncated, clipped, stale,
or released image lineage fails closed. An evidence-backed lease expires no
later than its oldest image/analysis evidence and is invalidated when either
observation is released. Pointer, keyboard, and silent retry remain absent.
`ActUIElement` consumes a lease atomically only at the native
dispatch boundary; rejection, timeout, cancellation, observation release, or
session close invalidates it fail-closed.

`Session.ActUIElement` and the `desktop.element-act` operation require a
separate deny-by-default
policy grant, then re-resolve the retained native identity and revalidate role,
state, bounds, action, target process/window, and title before native semantic
dispatch. An optional target-relative postcondition can require one state to be
present or absent, require focus or lack of focus, or require a `set-value`
action's live value to equal its private action value. RobotGo checks that
condition before consuming action quota, checks it again in the native final
gate, dispatches at most once, and polls only after dispatch. An already
satisfied condition succeeds without dispatch or action-rate consumption,
including when the action quota is exhausted. Every external semantic probe
in the precheck, native final gates, and post-dispatch polling consumes query
and observation quota and respects the semantic query rate; verification
attempts, interval, and timeout have separate deny-by-default policy bounds.
State, focus, and value conditions require their corresponding semantic
property grants. No condition path adds fallback or retry.
Checkboxes and switches expose the reversible `toggle` action with the
canonical `checked` state; radio buttons expose the one-way `press` action with
the canonical `selected` state. Windows UIA buttons backed by TogglePattern are
normalized to switches, while radio SelectionItem providers remain one-way
radio controls. Known native mixed checkbox and radio values remain observable
but do not emit `checked` or `selected`; the v1 condition model therefore treats
the corresponding `state-absent` condition as satisfied. Unknown native state
values and mixed switch values fail closed. A native backend that cannot
observe the required state, focus, value, or action fails closed instead of
treating a missing property as false or empty. Exact value checks never treat a
backend-bounded prefix as proof of equality with the private action value.
An explicit AT-SPI read-only state is projected as canonical `read-only` and
suppresses mutating press, toggle, and value actions; focus and pure disclosure
remain available.

Every `ActUIElement` return includes Action Proof v2 with opaque transaction
lineage, fixed resolution/authorization/execution/verification outcomes,
separate precheck and postcondition counts, final-gate status, and transient
cleanup state. It excludes target text, entered values, native references,
policy payloads, and raw backend errors. A backend error after native dispatch
remains `unverified-after-dispatch` even if a later probe happens to match, so
callers are never invited to retry an uncertain mutation. Verification status
`not-matched` requires a completed false probe; `failed` may have zero attempts
when a requested probe could not start.
An optional Trace v1 request adds a bounded, replay-neutral timeline for that
same semantic transaction. Capture remains deny-by-default: immutable policy
must allow the requested `metadata-only`, `semantic-redacted`,
`visual-redacted`, or `full-explicit` tier and set positive event-count,
serialized-byte, and lifetime bounds. The request still cannot authorize,
heal, retry, replay, or mutate anything. Every tier reports fixed lifecycle
codes, backend selection, dispatch, verification counts, cancellation, cleanup,
truncation, redaction, missing evidence, and export status. Higher tiers add
only bounded semantic and image-evidence provenance; Trace v1 never contains
locator text, action values, credentials, clipboard data, pixels, native
handles, unrestricted accessibility trees, lease tokens, or raw backend
errors. A configured `TraceSink` receives a defensive complete copy only when
both request and policy allow export. Export failure is returned separately as
`trace-export-failed` without rewriting Action Proof or the desktop outcome.

`Session.StartRecorder` adds an explicitly enabled, session-scoped semantic
recorder for self-owned workflows. Recorder policy is independent and
deny-by-default: `AllowRecorder`, maximum event count, retained bytes, and
lifetime must all be set, and the lifetime cannot exceed the session. Exactly
one recorder may be active. `Stop` returns Recorded Flow v1 and atomically
clears its temporary target bindings; cancellation, expiry, `Close`, and
`Session.Close` clear them without producing an artifact.

The recorder observes only bounded semantic inspection shape, privacy-reduced
resolver evidence, semantic action/postcondition kinds, terminal Action Proof
shape, and Trace lineage. It never retains action values, coordinates, pixels,
native window or element references, capability tokens, clipboard content, or
raw backend errors. Repeated semantic targets receive one stable recorded ID.
Observation and window identities are replaced by stable `source-N` and
`window-N` aliases that callers bind at replay time. Only an explicit
`reversible` action hint can produce an executable step. Coordinate input,
omitted values, native-reference operations, locator patches, OCR/visual
evidence, destructive or unknown-impact actions, missing postconditions,
missing or incomplete Trace, truncation, and unverified outcomes become
non-executable `REVIEW REQUIRED` items.

`RecordedFlow.Generate` deterministically formats a Go function plus an MCP
request-template fixture with pinned schema versions. Both list policy
prerequisites, accept operator-owned observation/window maps and confirmation
as inputs, and never create or broaden policy. Safe verified steps resolve a
fresh single-use capability lease before each semantic action. Review items
emit no action request. Generated replay checks verified Action Proof v2,
matched postconditions, cleanup, and complete matching Trace v1 evidence;
MCP fixtures state the same expected result. Generation itself performs no
desktop operation. The verified
semantic example demonstrates record → generate after one explicitly
confirmed self-owned toggle.

`Session.PlanVerifiedFlow` evaluates a bounded versioned sequence of future
resolve → act → verify transactions before any desktop side effect. It checks
the immutable catalog and policy, retained semantic observations and reviewed
OCR/visual evidence, target ambiguity, backend support, confirmation and
single-use lease requirements, Trace configuration, and conservative aggregate
action/query/observation/lease capacity. Fixed assumptions and timing fields
make current action/query rate gates, the minimum verified-flow schedule, and
remaining session lifetime explicit without treating worst-case quota as
mandatory runtime. Each ordered step is reported as
`feasible`, `conditionally-feasible`, `unsupported`, `policy-denied`,
`ambiguous`, `stale`, or `evidence-required` with fixed blocker and remediation
tokens. Reports are advisory only: planning never rediscovers the runtime,
opens a permission prompt, calls a desktop or analysis backend, emits audit or
Trace output, records an event, issues or reserves a lease, consumes quota,
heals a locator, or claims that future live verification succeeded. Target
names, window titles, observation/evidence IDs, native references, action
values, tokens, pixels, backend errors, and policy payloads are not echoed.
Malformed MCP arguments are also reduced to a fixed invalid-input response
rather than echoing the rejected value.
The `verified_flow_planner` example intentionally omits a live observation and
shows the resulting evidence requirement without reading or mutating the
desktop.

Catalog schema v16 advertises Verified Flow Plan v1, Recorded Flow v1, and recorder resource bounds in
addition to Trace v1 tiers and resource/export bounds, TargetSpec v2, resolver
modes, semantic and
reviewed OCR/visual strategies, provider/source/age/confidence bounds, lease
schema and bounds, adaptive threshold, and maximum ancestor depth while
retaining condition and verification bounds. Audit schema v6 adds payload-free
resolver source and evidence-age tokens to the existing mode/score/threshold
and lease lifecycle evidence. Lease tokens, OCR text, pixels, locator text,
action values, policy payloads, and native references are never copied into
resolver results, proofs, or audit events.

On Linux, an already-active AT-SPI2 bus provides the first native
adapter for exact process-and-title targets on GNOME, KDE, and other accessible
desktops. Its capability probe never starts the accessibility service; enable
desktop accessibility before RobotGo when the catalog reports it unavailable.
Inspection also fails explicitly if that pre-existing service disappears; it
never starts a session bus, accessibility bus, or registry as a side effect.
On Windows, the adapter accepts an exact process or native HWND plus title,
binds the observation to the resolved HWND/PID, and revalidates PID and title
after traversal. UI Automation runs on a private COM thread with automatic
focus disabled and fixed connection/transaction timeouts. Cross-process,
offscreen, password, and disallowed-role subtrees are pruned before content
reads; `SAFEARRAY`, `BSTR`, `VARIANT`, element, walker, and automation ownership
is released before return. The availability probe creates no window, reads no
element, and opens no consent dialog. On macOS, the adapter accepts an exact
process or CGWindowID plus title, applies a fixed native AX messaging timeout,
and binds every opaque observation reference to the PID, CGWindowID, and
bounded child-index path rather than an AX pointer. The path is resolved again
for every condition and exact final gate, so a reordered child cannot inherit
the former occupant's authorization. It queries process identity
before node metadata, prunes foreign-process, hidden, offscreen, secure-text,
and disallowed-role content before reads, and releases every retained
CoreFoundation/AX object before return. Its capability probe uses the
non-prompting trust check; permission-granted real-runtime evidence remains
pending under LAB-69, so implementation is not yet a stable-support claim.
The cross-platform example requires exactly one PID or Windows/macOS handle, an exact
title, and confirmation. It prints one bounded observation to standard output,
writes no file, and reads control values only with the separate
`-include-values` flag:

```bash
go run ./examples/semantic_ui -pid 1234 -title 'Self-owned fixture' -confirm
# Windows may bind the exact HWND instead:
go run ./examples/semantic_ui -handle 123456 -title 'Self-owned fixture' -confirm
# macOS may bind the exact CGWindowID the same way.
```

An action can reference a captured observation through
`ObservationPrecondition`. RobotGo recaptures the same internally retained
region immediately before input and rejects a changed target as `stale-target`.
Optional `capture-changed` or `capture-unchanged` verification then polls within
the policy's fixed attempt, interval, timeout, pixel, and observation budgets.
If input completed but proof did not, the result is `unverified` rather than a
misleading failure that might invite an unsafe retry. `AuditSink` receives only
payload-free lifecycle metadata; an intent-delivery failure prevents desktop
I/O, and a completion-delivery failure is returned alongside the actual action
outcome. Audit sinks are synchronous and must not call back into their invoking
session. `DryRun` never injects input, but a supplied observation precondition
still performs a real bounded recapture and consumes observation quota.

The example is validation-only by default and never injects input unless
`-act` is supplied explicitly:

```bash
go run ./examples/agent_session -operation observe
# Explicit sensitive read; pixels stay in memory and are zeroed on close.
go run ./examples/agent_session -operation observe -capture \
  -x 0 -y 0 -width 320 -height 200 -display 0
go run ./examples/agent_session -operation move -x 100 -y 100 -display 0
go run ./examples/agent_session -act -operation move -x 100 -y 100 -display 0
# Explicit sensitive read plus click mutation and bounded changed-region proof.
go run ./examples/agent_session -act -operation click -verify changed \
  -x 0 -y 0 -width 320 -height 200 -display 0
# Extended actions are also dry-run-only by default.
go run ./examples/agent_actions -operation scroll \
  -x 100 -y 100 -delta-y 1 -events 2 -display 0 -confirm
go run ./examples/agent_actions -operation chord \
  -key c -modifiers control -window-target 1234 \
  -window-title 'Self-owned fixture' -confirm
# Inspection-only by default; performs no capture.
go run ./examples/agent_conditions
# Explicit in-memory search or bounded wait; no image is written to disk.
go run ./examples/agent_conditions -allow-capture -mode find \
  -red 0 -green 120 -blue 255 -tolerance 0.05 \
  -x 0 -y 0 -width 320 -height 200 -display 0
go run ./examples/agent_conditions -allow-capture -mode wait \
  -red 0 -green 120 -blue 255 -tolerance 0.05 \
  -x 0 -y 0 -width 320 -height 200 -display 0
```

### Local MCP adapter for agents

`robotgo-mcp` exposes the policy-gated session to a local MCP client over
stdio by default. Its default surface covers `robotgo_capabilities`,
`robotgo_observe`, `robotgo_inspect_ui`, `robotgo_resolve_ui`,
`robotgo_plan_flow`, `robotgo_element_act`, `robotgo_find`, `robotgo_wait`,
`robotgo_wait_change`, `robotgo_wait_stable`, `robotgo_release_observation`,
`robotgo_act`, `robotgo_batch`, `robotgo_interrupt`, and `robotgo_close`.
`robotgo_view`, `robotgo_ocr`, `robotgo_detect_elements`, and
`robotgo_judge_visual` are registered only with the separate
`-allow-image-content` startup grant (and `robotgo_judge_visual` further
requires an explicit `VisualJudgmentProvider` such as `-visual-provider=typesafe`,
remaining zero-network by default). With no policy flag they remain
diagnostics-only: semantic inspection, capture, image content, visual queries,
display access, and desktop mutation are denied. `robotgo_act` and
`robotgo_batch` are also dry-run by default, so actual input needs both an
explicit policy and `mode: "execute"`; normal session confirmation rules still
apply.

Opt-in persistent local transports are also available without weakening
fail-closed defaults:
- `-transport=unix -unix-socket=/path/to/robotgo.sock` binds a private mode-`0600`
  Unix domain socket inside an owned mode-`0700` directory and keeps the warm
  agent session across sequential client reconnects.
- `-transport=http -http-listen=127.0.0.1:<port>` exposes authenticated
  loopback Streamable HTTP (`/mcp`, `/healthz`) with mandatory constant-time
  bearer token authentication (`-http-token-env`, mode-`0600`
  `-http-token-file`, or `-http-token-fd`), strict `Origin` rejection, and
  loopback `Host` validation. Adding `-enable-frame-stream` (requires
  `-allow-image-content` and `desktop.view`) also exposes authenticated
  damage-throttled JPEG frame endpoints (`/v1/frame`, `/v1/frames` SSE).

On Wayland, policies can set `"enable_damage_ring": true` (with
`damage_ring_slots` 2..4 and an allow-listed `damage_ring_display_id`) to keep
a zeroed double/triple ring buffer fed by `zwlr_screencopy_frame_v1.copy_with_damage`
for sub-5ms `desktop.view` reads and event-driven `desktop.wait-change` /
`desktop.wait-stable` waits. `desktop.view` also supports `"format": "jpeg"`,
area downsampling, `"if_changed_since"` + `"diff_threshold"` skip checks, and
`"require_fresh_after_action": true`.

Run it directly from the repository:

```bash
go run ./cmd/robotgo-mcp
```

Or install the local stdio server for an MCP host to launch:

```bash
go install ./cmd/robotgo-mcp
robotgo-mcp
```

An MCP-host entry can then use `robotgo-mcp` as its command without a network
URL. Stdout is reserved for MCP frames; diagnostics and startup errors go to
stderr. On Linux/Wayland workstations that should keep `robotgo-mcp` isolated
from the host desktop `seat0` and real `$HOME`, see the
[isolated headless Sway sandbox guide](docs/wayland-sandbox.md) and portable
[`robotgo-sandbox` agent skill](skills/robotgo-sandbox/SKILL.md).

To opt into more capability, pass a strict policy JSON file. This example
allows bounded observations and pointer moves on display 0, requires explicit
confirmation for every move, and still grants no text or capture access:

```json
{
  "allowed_operations": ["desktop.observe", "pointer.move"],
  "confirm_operations": ["pointer.move"],
  "allowed_display_ids": [0],
  "max_actions": 10,
  "max_text_runes": 0,
  "max_observations": 20,
  "max_capture_pixels": 0
}
```

```bash
robotgo-mcp -policy /absolute/path/to/policy.json
```

Policy input is size-bounded, rejects unknown fields and trailing JSON, and is
never read from stdin. MCP observation output includes sanitized diagnostics
and optional geometry, but never pixels or internal capture digests. Session
close zeroes any in-memory captures.

For focus-gated actions such as `keyboard.chord`, `allowed_windows` defaults to
strict exact numeric `target` (`process`/`handle`) + `expected_title` matching.
Policies can also configure `title_match` (`"exact"`, `"prefix"`, or
`"contains"`) or platform app-identity matchers (`"kind": "app"` with
`"app_id"`, optional `"expected_title"` and `"title_match"`) verified against
`GetActiveAppIDE` on Sway, Hyprland, and X11. For isolated single-purpose
sessions (such as a headless Sway sandbox) or compositors without active-window
queries, policies can explicitly set `"allow_unscoped_focus": true` (default
`false`, mutually exclusive with app-identity matchers) to allow focus-gated
chords without a numeric `target_pid` and unscoped relative pointer movement
(`pointer.move-relative`). Relative pointer movement is classified as
`elevated-mutation` (requiring confirmation, finite `max_relative_distance`,
`max_relative_steps`, and `max_relative_duration_ms` bounds, plus either
app-identity `allowed_windows` or `allow_unscoped_focus`) and supports direct
single-step deltas as well as interpolated multi-step motion without rounding
drift via `MoveRelativeImmediateE`. Time-bounded input hold leases
(`hold.acquire` / `hold.release`) extend the session-owned pressed-input model
for mouse buttons (with optional atomic `start_x`/`start_y`/`display_id`),
canonical modifiers, and allow-listed keys, enforcing `max_hold_ms` (hard cap
60 s), `max_concurrent_holds`, server-side TTL auto-release, LIFO cleanup on
timeout/disconnect/`Session.Close`, and fail-closed `require_hold_id` binding
on `pointer.move`, `pointer.move-relative`, `desktop.view`, and `hold.release`.

Semantic inspection is separately deny-by-default. A policy must identify the
exact allowed window title, roles, and properties and set every hard bound:

```json
{
  "allowed_operations": ["desktop.inspect-ui"],
  "allowed_windows": [
    {"target": 1234, "kind": "process", "expected_title": "Self-owned fixture"}
  ],
  "allowed_ui_roles": ["window", "button", "textbox", "password", "label"],
  "allowed_ui_properties": ["role", "name", "state", "bounds", "focus", "actions", "hierarchy"],
  "max_actions": 0,
  "max_text_runes": 0,
  "max_observations": 10,
  "max_queries": 10,
  "max_ui_elements": 200,
  "max_ui_tree_depth": 8,
  "max_ui_string_bytes": 16384,
  "min_ui_query_interval_ms": 250,
  "session_timeout_ms": 300000
}
```

This permits reading only the declared semantic projection; it does not grant
clicks, typing, focus changes, screenshots, OCR, or any other mutation/read.

Semantic mutation has its own deny-by-default `desktop.element-act` grant. It
accepts only a still-live `desktop.inspect-ui` observation and an element's
exact observed role, name, states, bounds, and action list. Immediately before
dispatch, RobotGo re-resolves the private AT-SPI, UI Automation, or macOS
Accessibility reference inside the same process/window/title and re-reads all
of those facts. Changed, sensitive, disabled, foreign, or unsupported elements
fail stale. Pointer, keyboard, clipboard, shell, and visual fallback are never
used. An observation with truncated or sanitized identity text remains readable
but cannot authorize mutation. Policy must additionally declare allowed
semantic actions, action quota, rate, per-action timeout, and value-byte limit
when `set-value` is allowed. Enabling postconditions also requires independent
verification bounds and enough query/observation capacity for the source
inspection, one precheck, up to three native final-gate probes, and all
configured post-dispatch attempts:

```json
{
  "allowed_operations": ["desktop.inspect-ui", "desktop.element-act"],
  "confirm_operations": ["desktop.element-act"],
  "allowed_windows": [
    {"target": 1234, "kind": "process", "expected_title": "Self-owned fixture"}
  ],
  "allowed_ui_roles": ["window", "dialog", "group", "checkbox", "switch"],
  "allowed_ui_properties": ["role", "name", "state", "bounds", "actions", "hierarchy"],
  "allowed_ui_actions": ["toggle"],
  "max_actions": 1,
  "ui_action_timeout_ms": 5000,
  "ui_verification_attempts": 3,
  "ui_verification_interval_ms": 50,
  "ui_verification_timeout_ms": 3000,
  "allowed_trace_tiers": ["metadata-only"],
  "max_trace_events": 16,
  "max_trace_bytes": 16384,
  "trace_lifetime_ms": 5000,
  "min_action_interval_ms": 50,
  "max_observations": 8,
  "max_queries": 8,
  "max_ui_elements": 200,
  "max_ui_tree_depth": 8,
  "max_ui_string_bytes": 16384,
  "min_ui_query_interval_ms": 50,
  "session_timeout_ms": 300000
}
```

Run the self-owned checkbox/switch example with:

```bash
go run ./examples/semantic_element_action \
  -pid 1234 -title 'Self-owned fixture' -role checkbox \
  -toggle 'Enable sync' -trace-tier metadata-only -confirm
```

Image observation is a separate, explicit sensitive-read boundary for GUIs
that accessibility cannot describe. It needs two independent keys: the MCP
process must start with `-allow-image-content`, and its immutable policy must
allow `desktop.view` with a concrete region and every resource bound. This
narrow example exposes at most 320×200 logical source pixels on display 0,
redacts the rightmost 80 pixels before any scaling, and returns at most a
320×200, 256 KiB PNG four times:

```json
{
  "allowed_operations": ["desktop.view"],
  "confirm_operations": ["desktop.view"],
  "allowed_display_ids": [0],
  "allowed_view_regions": [
    {"x": 0, "y": 0, "width": 320, "height": 200, "display_id": 0}
  ],
  "view_redaction_masks": [
    {"x": 240, "y": 0, "width": 80, "height": 200, "display_id": 0}
  ],
  "max_actions": 0,
  "max_text_runes": 0,
  "max_observations": 4,
  "max_view_source_pixels": 64000,
  "max_view_encoded_bytes": 262144,
  "max_view_width": 320,
  "max_view_height": 200,
  "max_views": 4,
  "max_concurrent_views": 1,
  "min_view_interval_ms": 500,
  "view_timeout_ms": 5000,
  "session_timeout_ms": 300000
}
```

```bash
robotgo-mcp -policy /absolute/path/to/view-policy.json -allow-image-content
```

`robotgo_view` accepts exactly one explicit `region` or `full_display_id` and
returns one `image/png` MCP content item plus pixel-free structured metadata.
A full display is deliberately broader and additionally requires
`"allow_full_display_view": true`; prefer a small `allowed_view_regions` entry
when the target is known. Redaction happens on the retained source frame before
its lineage digest, downscaling, and encoding, so redacted pixels cannot return
through action preconditions or verification.

On GNOME/KDE Wayland, repeated image views use a persistent ScreenCast stream.
Build the command with PipeWire support and request the consent session
explicitly; the flag is rejected unless both image content and portal use are
also granted by policy:

```bash
go install -tags pipewire ./cmd/robotgo-mcp
robotgo-mcp -policy /absolute/path/to/view-policy.json \
  -allow-image-content -start-portal-view
```

For that command, add `"allow_portal_view": true` to the policy. The desktop
may ask which monitor to share. RobotGo selects only a monitor stream, hides
the cursor, matches its geometry to the requested display, never opens consent
as a side effect of `robotgo_view`, and closes the portal session on every MCP
shutdown path. wlroots native screencopy does not need the portal flag.

Images are encoded in memory as validated metadata-free PNGs; RobotGo creates
no screenshot file, clears its owned raw encoded bytes after MCP serialization,
performs the view-to-transport handoff under the same lock used by shutdown,
tracks and clears pending bytes if serialization is skipped during shutdown,
and zeroes retained raw pixels on `robotgo_release_observation` or session
close. Serialized JSON-RPC buffers belong to the configured MCP SDK transport;
RobotGo does not mutate them because transports may retain responses for batch
delivery. There is no file at rest to encrypt. Once the configured MCP client
or model receives the image, its own copies, logs, and retention policy are
outside RobotGo's control. Use a
local trusted client, the narrowest region, redaction masks, short limits, and
release each returned observation as soon as the follow-up action or query is
complete. Visible image content is untrusted data: it cannot change policy,
grant an operation, or authorize an action by itself.

OCR and visual element proposals are separate schema-v8 sensitive-read
operations; neither is hidden inside `robotgo_observe` or `robotgo_view`.
They require a still-live `desktop.view` observation and an explicit analysis
rectangle contained by that observation. An analysis rectangle equal to the
whole retained view additionally requires `"allow_full_view_analysis": true`.
This policy extension permits English OCR and deterministic visual proposals
for subregions, while independently bounding source pixels, result count,
aggregate OCR bytes, calls, concurrency, rate, and duration:

```json
{
  "allowed_operations": ["desktop.view", "desktop.ocr", "desktop.detect-elements"],
  "allowed_display_ids": [0],
  "allowed_view_regions": [
    {"x": 0, "y": 0, "width": 320, "height": 200, "display_id": 0}
  ],
  "max_observations": 2,
  "max_view_source_pixels": 64000,
  "max_view_encoded_bytes": 262144,
  "max_view_width": 320,
  "max_view_height": 200,
  "max_views": 1,
  "max_concurrent_views": 1,
  "min_view_interval_ms": 500,
  "view_timeout_ms": 5000,
  "allowed_ocr_languages": ["eng"],
  "max_analysis_pixels": 32000,
  "max_ocr_boxes": 128,
  "max_ocr_text_bytes": 16384,
  "max_visual_elements": 128,
  "max_analyses": 4,
  "max_concurrent_analyses": 1,
  "min_analysis_interval_ms": 250,
  "analysis_timeout_ms": 5000,
  "session_timeout_ms": 300000
}
```

`robotgo_ocr` is available only in an `ocr && cgo` build. It feeds an
in-memory PNG directly to the Tesseract/Leptonica C APIs and returns sanitized word boxes;
the CLI Tesseract fallback is deliberately not used because it would require a
temporary image file. `robotgo_detect_elements` uses the built-in,
deterministic `contrast-components-v1` fallback and returns geometry only.
Both outputs carry their source observation, exact region, backend/model,
confidence, truncation/sanitization state, and `untrusted: true`. When immutable
policy also allows that exact source, provider, and evidence region, a non-empty
result additionally carries an opaque `evidence_id`. They never
include raw model diagnostics, hidden embeddings, or additional pixels.
Accessibility inspection remains the preferred semantic source.

The explicit local example performs no read until `-confirm` is present and
never writes an image:

```bash
go run ./examples/agent_image_analysis -confirm -mode detect \
  -x 0 -y 0 -width 320 -height 200 -display 0
go run -tags ocr ./examples/agent_image_analysis -confirm -mode ocr \
  -language eng -x 0 -y 0 -width 320 -height 200 -display 0
```

The review-only TargetSpec v2 example selects one proposal index from the
explicit analysis result and never mints a lease or dispatches an action:

```bash
go run ./examples/target_evidence_review -confirm -pid 1234 \
  -title 'Self-owned fixture' -role button -name 'Former label' \
  -x 0 -y 0 -width 320 -height 200 -display 0 -item 0
```

The corresponding policy fields are all deny-by-default. Provider values must
match the analysis metadata exactly; Go callers can use
`VisualAnalysisBackend`/`VisualAnalysisModel` or
`OCRAnalysisBackend`/`OCRAnalysisModel` instead of string literals:

```json
{
  "allowed_target_modes": ["strict", "review"],
  "allowed_target_evidence_sources": ["visual"],
  "allowed_target_evidence_providers": [
    {"source": "visual", "backend": "robotgo-visual", "model": "contrast-components-v1"}
  ],
  "allowed_target_evidence_regions": [
    {"x": 1, "y": 1, "width": 318, "height": 198, "display_id": 0}
  ],
  "adaptive_target_threshold": 90,
  "max_target_evidence_age_ms": 5000,
  "min_target_visual_confidence": 0.5
}
```

The view deadline bounds every supported platform path. Native Wayland passes
the deadline into screencopy setup and dispatch. Synchronous X11, macOS, and
Windows capture runs behind a cancelable ownership boundary, so the view and
session close can return at the deadline; if the native call completes later,
RobotGo wipes its returned pixels instead of publishing them. One shared slot
also bounds synchronous display-geometry preflight, preventing a stalled X11,
macOS, or Windows bounds query from holding the view action gate or session
close past the deadline. It prevents abandoned synchronous reads from
multiplying; later bounded requests can time out while waiting for that slot
without starting another native call.
When Wayland's two-second native safety timeout precedes a longer policy
deadline, RobotGo reports a backend timeout rather than a caller deadline or an
unsupported fallback. Action precondition and verification recaptures derived
from an image view use the same policy deadline and session-cancellation link.
The Pure-Go context entry clears and discards any native image that completes
after its caller has canceled. Native CGO Wayland capture follows the same
no-image-on-cancellation and pixel-zeroing contract.

The same `robotgo_act` tool also carries the bounded `pointer.scroll`,
`pointer.drag`, `keyboard.chord`, and `window.activate` request variants. They
remain absent from effective authority until every required allow list and
limit is present. For example, this policy grants only a short
Control+C chord and requires the extended-action rate and lifetime bounds:

```json
{
  "allowed_operations": ["keyboard.chord"],
  "allowed_keys": ["c"],
  "allowed_modifiers": ["control"],
  "allowed_windows": [
    {"target": 1234, "kind": "process", "expected_title": "Self-owned fixture"}
  ],
  "max_actions": 1,
  "max_text_runes": 0,
  "max_chord_keys": 2,
  "min_action_interval_ms": 100,
  "session_timeout_ms": 60000
}
```

The safe flow is: create a bounded semantic, metadata-only, or explicitly
enabled image observation; dry-run the typed action; confirm and execute it;
request bounded verification when needed; then release the observation.
Visible pixels, OCR text, or accessibility content never grant authority by
themselves. See the
[Autonomous GUI Control Plan](docs/plan/autonomous-gui-control.md).

Visual tools use the same explicit, bounded model as the Go API:

1. `robotgo_observe` can create one policy-approved in-memory capture.
2. `robotgo_find` searches only the supplied live observation ID and never
   captures implicitly.
3. `robotgo_wait` polls only the supplied region, with attempts, interval,
   timeout, display, query, observation, and pixel limits fixed by policy.
4. A matched wait retains one observation for follow-up queries. Call
   `robotgo_release_observation` as soon as it is no longer needed; closing the
   session remains the final cleanup boundary.

For example, a policy can opt into bounded visual queries on display 0 without
granting input control:

```json
{
  "allowed_operations": [
    "desktop.observe",
    "desktop.find-color",
    "desktop.wait-color"
  ],
  "allowed_display_ids": [0],
  "max_actions": 0,
  "max_text_runes": 0,
  "max_observations": 20,
  "max_capture_pixels": 76800,
  "max_queries": 20,
  "wait_attempts": 5,
  "wait_interval_ms": 250,
  "wait_timeout_ms": 5000
}
```

Find/wait results contain match state, global coordinates, attempts, and
observation lineage only. Target colors, tolerance, pixels, capture digests,
and raw backend errors never cross the MCP output boundary. See the
[adapter plan](docs/plan/agent-adapter-evaluation.md) and
[visual-condition plan](docs/plan/agent-visual-conditions.md) for the complete
security contract.

The condition is RGB with a normalized Euclidean tolerance from `0` (exact)
through `1` (maximum distance). Typical tool arguments are:

```json
{"observation_id":"observation-7","condition":{"red":0,"green":120,"blue":255,"tolerance":0.05}}
```

```json
{"region":{"x":0,"y":0,"width":320,"height":240,"display_id":0},"condition":{"red":0,"green":120,"blue":255,"tolerance":0.05}}
```

Release the observation ID returned by a matched wait with:

```json
{"observation_id":"observation-8"}
```

Release is cleanup-only and requires no additional desktop permission. Tool
listing and annotations describe the protocol surface; the immutable session
catalog and policy remain the authorization source of truth.

## Examples

The checked-in examples use this fork's module path and track the current API:

- [Mouse](examples/mouse/main.go)
- [Checked pointer input and Wayland cleanup (no input by default)](examples/checked_pointer/main.go)
- [Keyboard and clipboard](examples/key/main.go)
- [Screen capture and pixels](examples/screen/main.go)
- [Full-screen capture with backend reporting](examples/screen_full/main.go)
- [Cross-platform aggregate and per-output bounds](examples/display_bounds/main.go)
- [Policy-gated agent session](examples/agent_session/main.go)
- [Bounded agent actions](examples/agent_actions/main.go)
- [Privacy-safe agent visual conditions](examples/agent_conditions/main.go)
- [Review-only TargetSpec visual evidence](examples/target_evidence_review/main.go)
- [Verified semantic action with Trace and semantic flow generation](examples/semantic_element_action/main.go)
- [Linux capabilities](examples/linux_capabilities/main.go)
- [Cross-platform runtime capabilities](examples/runtime_capabilities/main.go)
- [Versioned runtime diagnostics](examples/runtime_diagnostics/main.go)
- [Pure-Go X11 input probe and opt-in demo](examples/purego_x11_input/main.go)
- [Pure-Go X11 window inspection and opt-in EWMH control](examples/purego_x11_window/main.go)
- [Pure-Go Windows input readiness and opt-in demo](examples/purego_windows_input/main.go)
- [Pure-Go Windows window inspection and opt-in control](examples/purego_windows_window/main.go)
- [Pure-Go macOS window inspection and opt-in control](examples/purego_macos_window/main.go)
- [Consent-aware RemoteDesktop portal input](examples/remote_desktop_input/main.go)
- [Persistent ScreenCast/PipeWire capture](examples/screencast_capture/main.go)
- [Bitmap-string and region color-search helpers](examples/capture_helpers/main.go)
- [Hyprland active-window maximize state](examples/wayland_window_state/main.go)
- [Explicit active-window handle and PID inspection](examples/window_identity/main.go)
- [Explicit window and client geometry](examples/window_geometry/main.go)
- [Window and process helpers](examples/window/main.go)
- [Display scaling](examples/scale/main.go)

Examples perform real desktop actions. Read them before running them, especially
the window/process example, which can close windows or terminate processes.
The Pure-Go X11 example is safe to run as capability inspection by default; it
performs global input only when both `-act` and an explicit action are supplied:

```bash
CGO_ENABLED=0 go run ./examples/purego_x11_input
CGO_ENABLED=0 go run ./examples/purego_x11_input -act -move 100,100
CGO_ENABLED=0 go run ./examples/purego_x11_input -act -key enter
CGO_ENABLED=0 go run ./examples/purego_x11_input -act -text "Hello"
```

Keyboard actions keep scratch mappings alive for two seconds before verified
cleanup. Increase `-settle` when the focused XKB client may process input later.

The Pure-Go X11 window example only inspects by default. State-changing
operations require `-act` and an explicit action:

```bash
CGO_ENABLED=0 go run ./examples/purego_x11_window
CGO_ENABLED=0 go run ./examples/purego_x11_window -pid 1234
CGO_ENABLED=0 go run ./examples/purego_x11_window -pid 1234 -act -maximize
```

The Pure-Go macOS window example is also inspection-only by default. It requires
Accessibility permission; mutation requires an explicit `-action`:

```bash
CGO_ENABLED=0 go run ./examples/purego_macos_window
CGO_ENABLED=0 go run ./examples/purego_macos_window -pid 1234
CGO_ENABLED=0 go run ./examples/purego_macos_window -action minimize
CGO_ENABLED=0 go run ./examples/purego_macos_window -action restore
```

On Windows, the Pure-Go example performs readiness checks only unless `-move`,
`-text`, `-paste`, or `-color` is supplied. `-paste` replaces the text
clipboard before sending Control+V:

```powershell
$env:CGO_ENABLED = "0"
go run ./examples/purego_windows_input
go run ./examples/purego_windows_input -move 400,300 -text "Hello"
go run ./examples/purego_windows_input -color -paste "Hello from the clipboard"
```

`SendInput` is subject to Windows User Interface Privilege Isolation: a
normal-integrity process cannot inject input into a higher-integrity target.
Persistent `KeyDown`/`MouseDown` state is owned by the backend and released by
`CloseMainDisplayE`; callers should still use balanced operations or `defer`
cleanup because process termination cannot run in-process cleanup.

The Windows window example is read-only by default. `-activate` and `-minimize`
are explicit opt-ins:

```powershell
$env:CGO_ENABLED = "0"
go run ./examples/purego_windows_window
go run ./examples/purego_windows_window -pid 1234
go run ./examples/purego_windows_window -handle 123456 -activate
go run ./examples/purego_windows_window -pid 1234 -minimize
```

## Testing

Run the default and explicit non-CGO contracts first:

```bash
go test ./...
CGO_ENABLED=0 go test ./...
go test -race ./input/portal
```

Linux X11 input has non-skipping Xvfb/XTEST CI checks. The deep Pure-Go suite
uses `us,de` layouts; a separate job applies the same public behavioral
contract and benchmark smoke to native CGO and Pure-Go binaries. It also proves
that native readiness rejects a reachable X server with XTEST disabled. Missing
X11 runtime support fails instead of skipping; see
[the testing guide](TEST.md#x11integration-native-and-pure-go-x11-input-and-window) for
the exact commands and prerequisites. The crash proof additionally inspects
`/proc/<pid>/task/<tid>/children` under a Linux child subreaper to verify that
the reported guardian is the exact child that exits and is reaped. The
[current decision-grade comparison](docs/performance/data/x11-2026-07-17-fd97f7e/summary.md)
measures the guardian path and retains native CGO as the X11 default while
Pure-Go remains the supported CGO-disabled backend. The earlier direct-path
sample remains linked from the performance report as historical evidence.
The stable remote checks and the six hosted Sway/wlroots native,
single-/multi-output, and portal-availability jobs are required by `main`
branch protection. Trusted `main` pushes also run real GNOME and KDE
RemoteDesktop and persistent ScreenCast checks automatically inside disposable
GitHub-hosted nested-KVM guests. The exact-candidate release gate additionally
requires the GNOME and KDE multi-output portal cells before it packages
evidence. These jobs do not use contributor workstations or self-hosted
runners.

Wayland and portal code has additional tagged suites:

```bash
go test -tags "wayland" ./...
go test -tags "portal" ./screen/portal -v
go test -tags "wayland test" ./screen -run TestScreencopy -v
go test -tags "wayland integration" . ./mouse ./window -v
```

See [TEST.md](TEST.md) for prerequisites, DRM tests, keyboard integration, and
opt-in compositor E2E checks.

Real Wayland input results are tracked in the
[versioned compatibility matrix](docs/compatibility/wayland-input.md).

## Documentation and roadmap

- [Go API reference](https://pkg.go.dev/go.izoone.com/robotgo)
- [Key names and conversion](docs/keys.md)
- [Testing guide](TEST.md)
- [Runtime compatibility and exact support claims](docs/compatibility/runtime-v1.md)
- [v1.0.0 install and migration notes](docs/releases/v1.0.0.md)
- [v1.0.5 macOS screen capture fix](docs/releases/v1.0.5.md)
- [v1.0.4 owned module identity](docs/releases/v1.0.4.md)
- [v1.0.3 image compatibility and qualification](docs/releases/v1.0.3.md)
- [v1.0.2 maintenance fixes and qualification](docs/releases/v1.0.2.md)
- [v1.0.1 patch fixes and qualification](docs/releases/v1.0.1.md)
- [Release evidence format and verification](docs/compatibility/release-evidence-v1.md)
- [Upstream compatibility audit](docs/compatibility/upstream-master.md)
- [X11 native-vs-Pure-Go evidence](docs/performance/x11-native-vs-purego.md)
- [Current Wayland support and backlog](docs/wayland-tasks.md)
- [Product roadmap](docs/plan/product-roadmap.md)
- [Autonomous GUI control plan](docs/plan/autonomous-gui-control.md)
- [Wayland implementation history](docs/wayland-history.md)

The bounded P002 reliability-hardening project is complete: Runtime Diagnostics
v1, native sanitizer/leak gates, a machine-readable Runtime Compatibility
Matrix, and a six-cell release-evidence workflow tie support claims to exact
source, test logs, build identity, and 29 named release checks. Published
releases receive a checksummed evidence bundle. The active reference is the
[Protected Real-Compositor Evidence Plan](docs/plan/real-compositor-evidence.md),
whose fail-closed preflight and sanitized evidence contract are implemented.
Automated hosted GNOME/KDE single- and multi-output portal execution, hosted
multi-output bounds, and the separate Sway/wlroots and Hyprland jobs are
implemented. The GNOME/KDE multi-output portal and bounds checks are exact
release gates; the current platform scope and permission-dependent exclusions
live in the versioned compatibility contract.
Phase 4 exposes the parity surface and now has a dedicated
[P006 window-geometry project](https://linear.app/riotbox/project/robotgo-or-p006-or-explicit-window-geometry-4af461c427fb).
`GetBoundsE`/`GetClientE` distinguish real window geometry from display
geometry; Sway provides active node/client bounds and Hyprland provides its
active compositor-reported window box, while unsupported compositor and target modes fail
explicitly. Hyprland also provides trustworthy active-window maximize query,
set, and restore with provider-aware dispatch for legacy `hyprlang` and 0.55+
Lua configurations, while Sway and generic wlroots retain explicit unsupported
query results where their available IPC lacks an equivalent state. The
preceding Linux/X11 evaluation is complete: shared
behavior is blocking CI, current guardian-path decision evidence is versioned,
and native CGO remains the default while Pure-Go supports CGO-disabled builds.
Pure-Go X11 now covers capture, input, and window introspection/control; its
EWMH mutations fail explicitly without a trustworthy window manager. The input
core is race-testable and its separate guardian performs bounded, claim-checked
cleanup after an application-process crash. Its request transport now reuses
bounded state and avoids double payload encoding, with versioned evidence
showing lower allocation cost. Balanced transient press/release pairs now share
one guardian request while preserving per-step crash-cleanup ownership and the
existing preflight/server-grab policy. Required remote checks now protect
`main`.
Pure-Go Windows input is a delivered platform slice, with hermetic transaction
tests and a blocking real input-desktop pointer probe on the Windows CI runner.
Pure-Go Windows window introspection/control is the next delivered slice, with
a self-owned Win32 test window covering PID/handle resolution, title, geometry,
state changes, activation, topmost state, and graceful close. Further macOS and
Windows backends remain selective work. Real
GNOME/KDE/wlroots validation is an independent Wayland release gate.

## Upstream and attribution

This fork descends from [go-vgo/robotgo](https://github.com/go-vgo/robotgo) and
preserves its history and license notices. The original RobotGo author is
[vz](https://github.com/vcaesar); upstream contributors remain credited in the
Git history and source headers. These links are intentionally upstream
attribution, not installation or support links for this fork.

Development, issues, CI, and current contributors for this fork live at:

- [marang/robotgo](https://github.com/marang/robotgo)
- [Issues](https://github.com/marang/robotgo/issues)
- [Current contributors](https://github.com/marang/robotgo/graphs/contributors)

## License

RobotGo is distributed under the [Apache License 2.0](LICENSE). Vendored or
generated components retain their applicable notices in the source tree.
