//go:build linux

package x11input

import (
	"errors"
	"fmt"
	"time"
)

// MoveClickPlan describes one checked transaction on a single X connection.
type MoveClickPlan struct {
	X, Y                int
	Button              Button
	Double, Smooth      bool
	LowDelay, HighDelay float64
	BeforeClick         time.Duration
}

// MoveClickChecked never opens a connection after dispatching the move.
// Check the selected display and pointer under the server grab immediately
// before each pulse (including after the inter-click gap).
func (backend *Backend) MoveClickChecked(p MoveClickPlan, selectDisplay func() (string, error)) error {
	if !x11ButtonStateObservable(p.Button) {
		return fmt.Errorf("%w: X11 cannot observe button %d", ErrUnsupported, p.Button)
	}
	if p.BeforeClick < 0 {
		return errors.New("robotgo: invalid X11 move/click delay")
	}
	if err := validateX11SmoothMove(p.X, p.Y, p.LowDelay, p.HighDelay); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	display, err := selectDisplay()
	if err != nil {
		return err
	}
	return backend.withPointerOwnershipLocked(p.Button, func(target *Backend) error {
		if err := target.openLocked(); err != nil {
			return err
		}
		selection := func() error {
			now, err := selectDisplay()
			if err != nil {
				return err
			}
			if display == "" || now != display || target.display != display {
				return fmt.Errorf("%w: selected X11 pointer display changed", ErrUnsupported)
			}
			return nil
		}
		check := func(state PointerState) error {
			if err := target.checkButtonAvailableLocked(p.Button); err != nil {
				return err
			}
			if state.OtherScreen {
				return fmt.Errorf("%w: pointer is not on selected X11 screen", ErrUnsupported)
			}
			if state.Mask&x11ButtonMask(p.Button) != 0 {
				return fmt.Errorf("%w: X11 button %d already held", ErrOwnership, p.Button)
			}
			return selection()
		}
		start, err := target.pointerStateLocked()
		if err != nil {
			return err
		}
		if err := target.checkPointerTargetLocked(p.X, p.Y); err != nil {
			return err
		}
		if err := check(start); err != nil {
			return err
		}
		if p.Smooth {
			plan := completeX11SmoothPlan(x11SmoothMovePlan{startX: int(start.RootX), startY: int(start.RootY), targetX: p.X, targetY: p.Y}, p.LowDelay, p.HighDelay)
			err = target.executeSmoothMoveLocked(plan)
		} else {
			err = target.moveLocked(p.X, p.Y)
		}
		if err != nil {
			return err
		}
		target.config.Sleep(p.BeforeClick)
		pulse := func() error {
			return target.clickButtonAtLocked(p.Button, func(s PointerState) error {
				if err := check(s); err != nil {
					return err
				}
				if int(s.RootX) != p.X || int(s.RootY) != p.Y {
					return errors.New("robotgo: pointer did not remain at requested click target")
				}
				return nil
			})
		}
		err = pulse()
		if err == nil && p.Double {
			target.config.Sleep(x11DoubleClickGap)
			err = pulse()
		}
		if errors.Is(err, errX11Connection) {
			return target.failLocked("click at checked target", err)
		}
		return err
	})
}
