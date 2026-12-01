//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
)

var errDragPressQueued = errors.New("robotgo: drag press remains queued on its owned pointer")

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
