//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"time"

	inputportal "go.izoone.com/robotgo/input/portal"
)

func lockLinuxMouse() func() {
	// This lock originated with the Wayland/X11 fallback transaction. Native
	// macOS and Windows now use the same lock because their Go ownership ledger
	// must also serialize package-level holds, clicks, and agent drags.
	waylandMouseMu.Lock()
	return waylandMouseMu.Unlock
}

func lockNativeMouseDisplay(server DisplayServer) func() {
	if runtime.GOOS == "linux" && nativeX11BackendCompiled() &&
		server == DisplayServerX11 {
		return lockNativeX11Display()
	}
	return func() {}
}

// runNativeMouseOperation scopes the shared X11 display lease to the native
// probe and event only. Callers retain the Linux mouse transaction lock while
// selecting a portal fallback, but portal I/O never holds nativeX11DisplayMu.
func runNativeMouseOperation(server DisplayServer, operation func() error) (ready bool, err error) {
	unlockDisplay := lockNativeMouseDisplay(server)
	defer unlockDisplay()
	if err := ensureWaylandMouseReady(server); err != nil {
		return false, err
	}
	return true, operation()
}

func ensureWaylandMouseReady(server DisplayServer) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	switch server {
	case DisplayServerX11:
		return nativeX11InputReadyLocked()
	case DisplayServerWayland:
		if !nativeWaylandMouseCompiled() {
			return fmt.Errorf("%w: robotgo was built without the Wayland mouse backend (build with -tags wayland)", ErrNotSupported)
		}
		if !nativeWaylandMouseProbe() {
			return fmt.Errorf("%w: zwlr_virtual_pointer_v1 is unavailable", ErrNotSupported)
		}
		return nil
	default:
		return fmt.Errorf("%w: no supported display server is selected", ErrNotSupported)
	}
}

// MouseReady reports whether the active display backend can inject mouse
// input. On Wayland it performs a real virtual-pointer protocol probe.
func MouseReady() error {
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	_, nativeErr := runNativeMouseOperation(server, func() error { return nil })
	if nativeErr == nil {
		return nil
	}
	if server == DisplayServerWayland {
		if used, err := withRemoteDesktopInput(inputportal.DevicePointer, func(remoteDesktopInputSession) error { return nil }); used {
			return err
		}
	}
	return nativeErr
}

func nativeWaylandMouseReady() error {
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	_, err := runNativeMouseOperation(server, func() error { return nil })
	return err
}

func moveAbsoluteWithFallback(
	x, y int,
	displayID []int,
	server DisplayServer,
	native func() (bool, error),
	portal func(int, int, []int) (bool, error),
) (usedPortal bool, err error) {
	ready, nativeErr := native()
	if nativeErr == nil {
		return false, nil
	}
	if shouldTryRemoteDesktopAfterNative(server, ready, nativeErr) {
		used, portalErr := portal(x, y, displayID)
		if used {
			return true, portalErr
		}
	}
	return false, nativeErr
}

func moveE(x, y int, applyDelay bool, displayId ...int) error {
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	usedPortal, err := moveAbsoluteWithFallback(
		x, y, displayId, server,
		func() (bool, error) {
			return runNativeMouseOperation(server, func() error {
				nativeX, nativeY := moveScaleLocked(x, y, displayId...)
				return nativeMoveMouse(nativeX, nativeY)
			})
		},
		tryRemoteDesktopMoveAbsolute,
	)
	if usedPortal {
		if applyDelay {
			return finishRemoteDesktopMouseEvent(err, 0)
		}
		return err
	}
	if err != nil {
		return err
	}

	if applyDelay {
		MilliSleep(currentMouseDelay())
	}
	return nil
}

// MoveRelativeE moves the mouse by a relative delta and reports backend
// availability errors.
func MoveRelativeE(x, y int) error {
	return moveRelativeE(x, y, true)
}

func moveRelativeImmediateE(x, y int) error {
	return moveRelativeE(x, y, false)
}

const (
	minWaylandFixedInt = math.MinInt32 / 256
	maxWaylandFixedInt = math.MaxInt32 / 256
)

func validateNativeRelativeDelta(server DisplayServer, dx, dy int) error {
	switch server {
	case DisplayServerX11:
		if dx < math.MinInt16 || dx > math.MaxInt16 || dy < math.MinInt16 || dy > math.MaxInt16 {
			return fmt.Errorf("%w: X11 relative pointer delta (%d, %d) exceeds int16 bounds", ErrInputNotApplied, dx, dy)
		}
	case DisplayServerWayland:
		if dx < minWaylandFixedInt || dx > maxWaylandFixedInt || dy < minWaylandFixedInt || dy > maxWaylandFixedInt {
			return fmt.Errorf("%w: Wayland relative pointer delta (%d, %d) exceeds wl_fixed_t bounds", ErrInputNotApplied, dx, dy)
		}
	}
	return nil
}

func moveRelativeE(x, y int, applyDelay bool) error {
	if runtime.GOOS != "linux" {
		if applyDelay {
			return MoveE(MoveArgs(x, y))
		}
		return fmt.Errorf("%w: native relative pointer movement is unavailable on %s", ErrNotSupported, runtime.GOOS)
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	ready, nativeErr := runNativeMouseOperation(server, func() error {
		dx, dy := x, y
		if applyDelay {
			dx, dy = moveScaleLocked(x, y)
		}
		if err := validateNativeRelativeDelta(server, dx, dy); err != nil {
			return err
		}
		return nativeMoveMouseRelativeChecked(dx, dy)
	})
	if nativeErr != nil {
		if shouldTryRemoteDesktopAfterNative(server, ready, nativeErr) {
			used, err := tryRemoteDesktopMoveRelative(x, y)
			if used {
				if applyDelay {
					return finishRemoteDesktopMouseEvent(err, 0)
				}
				return err
			}
		}
		return nativeErr
	}
	if applyDelay {
		MilliSleep(currentMouseDelay())
	}
	return nil
}

// LocationE returns the observed pointer position. On Wayland, only an
// authenticated Hyprland session can report global logical coordinates.
func LocationE() (int, int, error) {
	if waylandLocationSelected() {
		return waylandPointerLocation()
	}
	unlock := func() {}
	if runtime.GOOS == "linux" {
		switch selectedDisplayServer() {
		case DisplayServerX11:
		default:
			return 0, 0, fmt.Errorf("%w: no supported display server is selected", ErrNotSupported)
		}
		unlock = lockNativeX11Display()
		if err := nativeX11DisplayReadyLocked(); err != nil {
			unlock()
			return 0, 0, err
		}
	}
	defer unlock()
	x, y := nativeMouseLocation()

	if currentScale() || runtime.GOOS == "windows" {
		f := scaleFLocked()
		x, y = Scaled0(x, f), Scaled0(y, f)
	}

	return x, y, nil
}

func clickE(applyDelay bool, args ...interface{}) error {
	name, double, err := parseClickArguments(args)
	if err != nil {
		return err
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	name = canonicalMouseHoldName(name)
	if _, held := mouseHolds[name]; held {
		return ErrInputOwnership
	}
	server := selectedDisplayServer()
	ready, nativeErr := runNativeMouseOperation(server, func() error {
		if runtime.GOOS == "windows" {
			return clickTrackedNativeMouseHold(
				mouseHolds,
				name,
				double,
				func(down bool) error { return nativeTrackedMouseToggle(name, down) },
				time.Sleep,
			)
		}
		return nativeClickMouse(name, double)
	})
	if nativeErr != nil {
		if shouldTryRemoteDesktopAfterNative(server, ready, nativeErr) {
			used, err := tryRemoteDesktopClick(name, double)
			if used {
				if applyDelay {
					return finishRemoteDesktopMouseEvent(err, 0)
				}
				return err
			}
		}
		return nativeErr
	}

	if applyDelay {
		MilliSleep(currentMouseDelay())
	}
	return nil
}

// Toggle toggle the mouse, support button:
//
//		"left", "center", "right",
//	 "wheelDown", "wheelUp", "wheelLeft", "wheelRight"
//
// Examples:
//
//	robotgo.Toggle("left") // default is down
//	robotgo.Toggle("left", "up")
func Toggle(key ...interface{}) error {
	name, down, err := parseToggleArguments(key)
	if err != nil {
		return err
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	name = canonicalMouseHoldName(name)
	return withCheckedPortalToggle(name, down, func() error { return toggleMouseLocked(name, down, len(key) > 2) })
}

func toggleMouseLocked(name string, down, applyDelay bool) error {
	if runtime.GOOS != "linux" {
		if err := toggleTrackedNativeMouseHold(
			mouseHolds,
			name,
			down,
			func(down bool) error { return nativeTrackedMouseToggle(name, down) },
		); err != nil {
			return err
		}
		if applyDelay {
			MilliSleep(currentMouseDelay())
		}
		return nil
	}
	if hold, ok := mouseHolds[name]; ok && !down && hold.checkedDrag {
		unlockDisplay := lockNativeMouseDisplay(hold.server)
		defer unlockDisplay()
		return releaseCheckedDragLocked(name, hold, nativeCheckedDragToggle)
	}
	server := selectedDisplayServer()

	if !down {
		hold, ok := mouseHolds[name]
		if !ok {
			return ErrInputOwnership
		}
		if hold.backend == persistentInputBackendPortal {
			_, err := tryPortalMouseUp(hold)
			delete(mouseHolds, name)
			return err
		}
		_, nativeErr := runNativeMouseOperation(hold.server, func() error {
			return nativeToggleMouse(name, false, "release mouse button")
		})
		if nativeErr == nil || errors.Is(nativeErr, ErrInputOwnership) {
			delete(mouseHolds, name)
		}
		return nativeErr
	}

	if activeMouseHoldLocked(name) {
		return ErrInputOwnership
	}
	ready, nativeErr := runNativeMouseOperation(server, func() error {
		return nativeToggleMouse(name, true, "press mouse button")
	})
	if nativeErr != nil {
		if shouldTryRemoteDesktopAfterNative(server, ready, nativeErr) {
			if used, hold, err := tryPortalMouseDown(server, name); used {
				if err == nil {
					mouseHolds[name] = hold
				}
				return err
			}
		}
		return nativeErr
	}
	mouseHolds[name] = mouseHold{
		backend: persistentInputBackendNative,
		server:  server,
	}
	if applyDelay {
		MilliSleep(currentMouseDelay())
	}

	return nil
}

func scrollE(x, y int, applyDelay bool, args ...int) error {
	msDelay, validationErr := parseScrollDelay(args)
	if validationErr != nil {
		return validationErr
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	ready, nativeErr := runNativeMouseOperation(server, func() error {
		nativeScrollMouse(x, y)
		return nil
	})
	if nativeErr != nil {
		if shouldTryRemoteDesktopAfterNative(server, ready, nativeErr) {
			used, err := tryRemoteDesktopScroll(x, y)
			if used {
				if applyDelay {
					return finishRemoteDesktopMouseEvent(err, msDelay)
				}
				return err
			}
		}
		return nativeErr
	}
	if applyDelay {
		MilliSleep(currentMouseDelay() + msDelay)
	}
	return nil
}
