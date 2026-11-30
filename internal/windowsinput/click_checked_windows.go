//go:build windows

package windowsinput

import (
	"errors"

	"go.izoone.com/robotgo/internal/pointerclick"
)

// MoveClickChecked serializes this whole action with RobotGo input and Close.
// Each Win32 button pulse is one SendInput batch, but it does not carry an
// absolute destination: external input can still race the final observation.
func (backend *Backend) MoveClickChecked(p pointerclick.Plan) error {
	flag, key, err := mouseButton(p.Button)
	if err != nil {
		return err
	}
	if err = validateCoordinate(p.X); err != nil {
		return err
	}
	if err = validateCoordinate(p.Y); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err = backend.mouseReadyLocked(); err != nil {
		return err
	}
	x, y := int32(p.X), int32(p.Y)
	if err = backend.system.CheckPointerTarget(x, y); err != nil {
		return err
	}
	if err = backend.buttonAvailableLocked(flag, key); err != nil {
		return err
	}
	if p.Smooth {
		move, err := backend.planSmoothMoveLocked(p.X, p.Y, false, p.LowDelay, p.HighDelay)
		if err != nil {
			return err
		}
		if err = backend.executeSmoothMoveLocked(move); err != nil {
			return err
		}
	} else if err = backend.system.SetCursorPosition(x, y); err != nil {
		return err
	}
	return p.Pulses(backend.sleep, doubleClickGap, func(int) error {
		if err := backend.buttonAvailableLocked(flag, key); err != nil {
			return err
		}
		if err := backend.verifyPointerTargetLocked(x, y); err != nil {
			return err
		}
		err := backend.sendTrackedLocked([]trackedInput{trackedButtonInput(flag, true), trackedButtonInput(flag, false)})
		if _, held := backend.ownedButtons[flag]; err != nil && held {
			return errors.Join(pointerclick.ErrReleasePending, err)
		}
		return err
	})
}
