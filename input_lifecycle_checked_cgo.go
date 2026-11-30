//go:build cgo

package robotgo

import (
	"errors"
	"runtime"
)

// CloseWaylandInputE cancels pending portal input, closes the retained session
// and tears down RobotGo's Wayland virtual devices. It attempts independent
// cleanup even on failure. A virtual pointer with a retryable, owned button
// release remains open; retry this call or Up. Other platforms are unsupported.
func CloseWaylandInputE() error {
	if runtime.GOOS != "linux" {
		return ErrNotSupported
	}
	return closeWaylandInputChecked(func() error {
		return closeOwnedWaylandPointerLocked(nativeCheckedDragToggle, nativeCloseWaylandMouse)
	})
}

func closeWaylandInputChecked(closePointer func() error) error {
	reopen := beginRemoteDesktopInputClose()
	defer reopen()
	portalErr := closeRemoteDesktopInputSession()
	waylandMouseMu.Lock()
	defer waylandMouseMu.Unlock()
	linuxKeyboardMu.Lock()
	defer linuxKeyboardMu.Unlock()
	mouseErr := closePointer()
	// Destroying the virtual keyboard removes that device's own pressed
	// keys. Its native destructor has no status or retryable retained handle.
	closeWaylandKeyboard()
	clearNativeKeyboardStateLocked(DisplayServerWayland)
	clearPortalMouseStateLocked()
	clearPortalKeyboardStateLocked()
	return errors.Join(portalErr, mouseErr)
}

func closeOwnedWaylandPointerLocked(toggle func(DisplayServer, string, bool) error, closePointer func()) error {
	var releaseErr error
	retry := false
	for name, hold := range mouseHolds {
		if hold.backend != persistentInputBackendNative || hold.server != DisplayServerWayland {
			continue
		}
		err := toggle(hold.server, name, false)
		releaseErr = errors.Join(releaseErr, err)
		if err == nil || errors.Is(err, ErrInputOwnership) {
			delete(mouseHolds, name)
		} else {
			// Retry on the same pointer only, without reopening or probing any
			// other backend, even when the environment changes before Up.
			hold.checkedDrag = true
			mouseHolds[name] = hold
			retry = true
		}
	}
	if retry {
		return errors.Join(ErrInputReleasePending, releaseErr)
	}
	closePointer()
	return releaseErr
}
