//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"runtime"
)

var errDragPressQueued = errors.New("robotgo: drag press remains queued on its owned pointer")

func checkedDrag(x, y int, button string, smooth *checkedSmoothMoveOptions) error {
	unlock := lockLinuxMouse()
	defer unlock()
	server := selectedDisplayServer()
	if runtime.GOOS != "linux" {
		server = DisplayServerUnknown
	}
	if server == DisplayServerX11 {
		return errCheckedX11ButtonOwnership
	}
	if activeMouseHoldLocked(button) || checkedPortalPressBlocked(button) {
		return ErrInputOwnership
	}
	if err := checkedMouseSelectorError(server); err != nil {
		return err
	}
	_, err := runCheckedNativePointerOperation(server, func() error {
		var movement func() error
		if smooth != nil {
			plan, err := prepareSmoothNativeLocked(x, y, false, *smooth, server)
			if err != nil {
				return err
			}
			movement = func() error { MilliSleep(50); return plan.run(true) }
		} else {
			scale, err := checkedSmoothNativeScaleLocked(server)
			if err != nil {
				return err
			}
			tx, ty, err := checkedSmoothTarget(x, y, scale, server)
			if err != nil {
				return err
			}
			if server == DisplayServerWayland {
				err = nativeCheckedWaylandDragTarget(tx, ty)
			} else {
				err = nativeCheckSmoothEndpoint(tx, ty)
			}
			if err != nil {
				return err
			}
			movement = func() error {
				moveErr := nativeCheckedSmoothStep(tx, ty, button, server)
				if server == DisplayServerWayland {
					return moveErr // Native Wayland has no global cursor observation.
				}
				return errors.Join(moveErr, nativeObservePointerEndpoint(tx, ty))
			}
		}
		return runCheckedDragLocked(button, server, nativeCheckedDragToggle, movement)
	})
	// Portal button notifications have no atomic acquire-if-unheld operation.
	// Do not turn a failed native transaction into an unowned release.
	return err
}

// The caller holds both the mouse lease and (when applicable) the display
// lease. No other RobotGo operation may swap out or release this acquisition.
func runCheckedDragLocked(button string, server DisplayServer, toggle func(DisplayServer, string, bool) error, move func() error) error {
	if _, held := mouseHolds[button]; held {
		return ErrInputOwnership
	}
	downErr := toggle(server, button, true)
	if downErr != nil && !errors.Is(downErr, errDragPressQueued) {
		return downErr
	}
	hold := mouseHold{backend: persistentInputBackendNative, server: server, checkedDrag: true}
	mouseHolds[button] = hold
	var moveErr error
	if downErr == nil {
		moveErr = move()
	}
	return errors.Join(downErr, moveErr, releaseCheckedDragLocked(button, hold, toggle))
}

func releaseCheckedDragLocked(button string, hold mouseHold, toggle func(DisplayServer, string, bool) error) error {
	if !hold.checkedDrag || mouseHolds[button] != hold {
		return ErrInputOwnership
	}
	err := toggle(hold.server, button, false)
	if err == nil || errors.Is(err, ErrInputOwnership) {
		delete(mouseHolds, button)
		return err
	}
	return errors.Join(fmt.Errorf("%w: drag button %s", ErrInputReleasePending, button), err)
}
