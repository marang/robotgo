//go:build cgo

package robotgo

import (
	"errors"
	"runtime"
	"strings"
)

// SetXDisplayName set XDisplay name (Linux)
func SetXDisplayName(name string) error {
	if strings.IndexByte(name, 0) >= 0 {
		return errors.New("robotgo: X11 display name contains NUL")
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	unlockKeyboard := lockLinuxKeyboard()
	defer unlockKeyboard()
	unlockDisplay := lockNativeX11Display()
	defer unlockDisplay()
	return finishMainDisplayLocked(func() error { return nativeSetXDisplayName(name) })
}

// CloseMainDisplay closes the main display and ignores cleanup errors for
// compatibility. Prefer CloseMainDisplayE in new code.
func CloseMainDisplay() { _ = CloseMainDisplayE() }

// CloseMainDisplayE releases RobotGo-owned native mouse holds, X11 keys, and
// residual Windows Unicode input, then closes the native main display. Failed
// mouse and Windows Unicode releases remain owned so a later call can retry.
func CloseMainDisplayE() error {
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	unlockKeyboard := lockLinuxKeyboard()
	defer unlockKeyboard()
	unlockDisplay := lockNativeX11Display()
	defer unlockDisplay()
	return finishMainDisplayLocked(func() error { nativeCloseMainDisplay(); return nil })
}

func finishMainDisplayLocked(changeDisplay func() error) error {
	return finishMainDisplayOwnership(
		func() error { return releaseNativeMouseHoldsLocked(DisplayServerX11) },
		func() error {
			err := releaseNativeX11KeyboardOwnershipLocked()
			if !errors.Is(err, ErrInputReleasePending) {
				clearNativeKeyboardStateLocked(DisplayServerX11)
			}
			return err
		},
		changeDisplay,
	)
}

func finishMainDisplayOwnership(releasePointer, releaseKeys, changeDisplay func() error) error {
	pointerErr := releasePointer()
	keyErr := releaseKeys()
	err := errors.Join(pointerErr, keyErr)
	if runtime.GOOS == "linux" && errors.Is(err, ErrInputReleasePending) {
		return err // Both releases were attempted; only the connection must survive.
	}
	return errors.Join(err, changeDisplay())
}

// CloseWaylandInput releases persistent virtual-pointer and virtual-keyboard
// protocol objects. A later input call reconnects lazily.
//
// Deprecated: use [CloseWaylandInputE] to observe cleanup failures.
func CloseWaylandInput() {
	// Cancel portal I/O before waiting for a device transaction lock. Portal
	// operations hold one of these locks while using their cancellable context.
	_ = CloseRemoteDesktopInput()
	waylandMouseMu.Lock()
	defer waylandMouseMu.Unlock()
	linuxKeyboardMu.Lock()
	defer linuxKeyboardMu.Unlock()
	_ = releaseNativeMouseHoldsLocked(DisplayServerWayland)
	nativeCloseWaylandMouse()
	closeWaylandKeyboard()
	clearNativeKeyboardStateLocked(DisplayServerWayland)
	clearPortalMouseStateLocked()
	clearPortalKeyboardStateLocked()
}
