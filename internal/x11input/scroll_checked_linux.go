//go:build linux

package x11input

import (
	"errors"
	"fmt"
)

func (backend *Backend) checkButtonAvailableLocked(button byte) error {
	s, err := backend.conn.checkedButton(backend.root, button)
	if err != nil {
		return errors.Join(errX11Connection, err)
	}
	if !s.Identity {
		return fmt.Errorf("%w: X11 button %d does not have an observable identity mapping", ErrUnsupported, button)
	}
	if s.OtherScreen {
		return fmt.Errorf("%w: pointer is not on selected X11 screen", ErrUnsupported)
	}
	if s.Down {
		return fmt.Errorf("%w: X11 button %d already held", ErrOwnership, button)
	}
	return nil
}

// ScrollChecked pulses only the selected connection. No display/server grab
// or backend lock spans the caller's inter-pulse delays.
func (backend *Backend) ScrollChecked(x, y int, display string, selected func() error, run func(func() error) error) (err error) {
	if x != 0 {
		return fmt.Errorf("%w: X11 cannot observe horizontal wheel holds", ErrUnsupported)
	}
	steps, err := x11ScrollSteps(y)
	if err != nil {
		return err
	}
	if steps == 0 {
		return run(selected)
	}
	button := byte(x11ButtonWheelUp)
	if y < 0 {
		button = x11ButtonWheelDown
	}
	hasState := func(b *Backend) bool {
		return len(b.buttons) != 0 || len(b.keyRefs) != 0 || len(b.scratchByKeysym) != 0
	}
	changed := fmt.Errorf("%w: X11 scroll connection changed", ErrUnsupported)
	backend.mu.Lock()
	if backend.cleanupPending || (backend.conn != nil && backend.display != display) {
		backend.mu.Unlock()
		return changed
	}
	if _, held := backend.buttons[button]; held {
		backend.mu.Unlock()
		return ErrOwnership
	}
	target := backend
	var generation uint64
	originGeneration := backend.eventGeneration
	if hasState(backend) {
		// A broken guardian's close/recovery must never release prior input.
		// Dial exactly the original display; do not resolve a replacement.
		target = New(backend.config)
	} else if target.conn != nil {
		generation = target.eventGeneration
	}
	backend.mu.Unlock()
	if target != backend {
		defer func() { err = errors.Join(err, target.Close()) }()
	}
	return run(func() error {
		if target != backend {
			// A user's explicit close/rebind of the original connection also
			// invalidates the isolated transaction opened to spare its holds.
			backend.mu.Lock()
			defer backend.mu.Unlock()
			if backend.cleanupPending || backend.conn == nil || backend.display != display || backend.eventGeneration != originGeneration {
				return changed
			}
		}
		target.mu.Lock()
		defer target.mu.Unlock()
		if err := selected(); err != nil {
			return err
		}
		if target.cleanupPending || (target.conn != nil && target.display != display) ||
			(generation != 0 && (target.conn == nil || target.eventGeneration != generation)) {
			return changed
		}
		if hasState(target) {
			return ErrOwnership
		}
		if target.conn == nil {
			if err := target.openDisplayLocked(display); err != nil {
				return err
			}
		}
		if err := target.eventDrainErrorLocked(); err != nil {
			return target.failLocked("checked scroll", err)
		}
		generation = target.eventGeneration
		target.checkedPhysical = button
		defer func() { target.checkedPhysical = 0 }()
		for i := uint64(0); i < steps; i++ {
			if err := selected(); err != nil {
				return err
			}
			if err := target.pulseButtonTransactionLocked(button); err != nil {
				if errors.Is(err, errX11Connection) {
					return target.failLocked("checked scroll", err)
				}
				return err
			}
		}
		return nil
	})
}
