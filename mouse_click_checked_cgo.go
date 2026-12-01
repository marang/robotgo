//go:build cgo && linux

package robotgo

import (
	"errors"
	"fmt"
)

func (p checkedClickPlan) execute(server DisplayServer) error {
	if server == DisplayServerX11 {
		return errCheckedX11ButtonOwnership
	}
	unlock := lockLinuxMouse()
	defer unlock()
	name := canonicalMouseHoldName(p.button)
	if activeMouseHoldLocked(name) || checkedPortalPressBlocked(name) {
		return ErrInputOwnership
	}
	if server != DisplayServerWayland {
		return ErrNotSupported
	}
	if name != "left" && name != "right" && name != "center" {
		return fmt.Errorf("%w: use scrolling for wheel input on this backend", ErrNotSupported)
	}
	ready, err := runCheckedNativePointerOperation(server, func() error {
		if p.smooth != nil {
			return errWaylandAbsoluteSmoothing
		}
		tx, ty, err := checkedWaylandButtonTargetLocked(p.x, p.y)
		if err != nil {
			return err
		}
		return p.run(func() error { return nativeCheckedWaylandMove(tx, ty) }, func() error {
			count := 1
			if p.double {
				count = 2
			}
			for i := 1; i <= count; i++ {
				if i != 1 {
					MilliSleep(200)
				}
				if !checkedNativeEndpointMatchesLocked(server) {
					return errCheckedPointerAffinity
				}
				toggle := func(server DisplayServer, button string, down bool) error {
					return nativeCheckedClickToggleAt(server, button, down, tx, ty)
				}
				if err := runCheckedDragLocked(name, server, toggle, func() error {
					MilliSleep(5)
					return nil
				}); err != nil {
					return err
				}
			}
			return nil
		}, waitCheckedPointer, true)
	})
	// A move (or even the first button of a double click) may already have
	// succeeded. Never replay any part of an admitted operation on the portal.
	if !ready && !errors.Is(err, errCheckedPointerAffinity) {
		if used, portalErr := p.tryPortal(true); used {
			return portalErr
		}
	}
	return err
}
