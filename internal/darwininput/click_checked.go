package darwininput

import (
	"errors"

	"go.izoone.com/robotgo/internal/pointerclick"
)

// MoveClickChecked keeps the device, target, ownership checks and pulse
// count under one backend lock; Close and other package input cannot interleave.
func (backend *Backend) MoveClickChecked(p pointerclick.Plan) error {
	button, err := resolveMouseButton(p.Button)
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
	s, err := backend.readyLocked()
	if err != nil {
		return err
	}
	target := point{X: float64(p.X), Y: float64(p.Y)}
	if err = s.CheckPointerTarget(target); err != nil {
		return err
	}
	if err = backend.buttonAvailableLocked(s, button); err != nil {
		return err
	}
	if p.Smooth {
		move, err := backend.planSmoothMoveLocked(s, p.X, p.Y, false, p.LowDelay, p.HighDelay)
		if err != nil {
			return err
		}
		err = backend.executeSmoothMoveLocked(s, move, eventMouseMoved, buttonLeft)
		if err != nil {
			return err
		}
	} else {
		if err = s.PostMouse(eventMouseMoved, target, buttonLeft, 0); err != nil {
			return err
		}
		backend.lastLocation, backend.hasLocation = target, true
	}
	return p.Pulses(backend.sleep, doubleClickGap, func(count int) error {
		pos, err := s.CursorPosition()
		if err != nil {
			return err
		}
		if pos != target {
			return errors.New("pointer did not remain at the requested Quartz click target")
		}
		if err = backend.buttonAvailableLocked(s, button); err != nil {
			return err
		}
		// Quartz carries a destination in the event itself; use the requested
		// point, not a second, independently sampled cursor position.
		if err = backend.pressLocked(s, button, target, int64(count)); err != nil {
			return err
		}
		if err = backend.releaseLocked(s, button, target, int64(count)); err != nil {
			return errors.Join(pointerclick.ErrReleasePending, err)
		}
		return nil
	})
}
