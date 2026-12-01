//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"runtime"
)

func (p checkedClickPlan) execute(server DisplayServer) error {
	if runtime.GOOS == "linux" && server == DisplayServerX11 {
		return errCheckedX11ButtonOwnership
	}
	unlock := lockLinuxMouse()
	defer unlock()
	name := canonicalMouseHoldName(p.button)
	if activeMouseHoldLocked(name) || checkedPortalPressBlocked(name) {
		return ErrInputOwnership
	}
	wayland := runtime.GOOS == "linux" && server == DisplayServerWayland
	if name != "left" && name != "right" && name != "center" {
		return fmt.Errorf("%w: use scrolling for wheel input on this backend", ErrNotSupported)
	}
	ready, err := runCheckedNativePointerOperation(server, func() error {
		var beforeMove func() error
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			beforeMove = func() error { return nativeDesktopButtonAvailable(name) }
		}
		var move func() error
		var tx, ty int
		if p.smooth != nil {
			plan, err := prepareSmoothNativeLocked(p.x, p.y, false, *p.smooth, server)
			if err != nil {
				return err
			}
			tx, ty = plan.endX, plan.endY
			move = func() error { return plan.run(false) }
		} else {
			f, err := checkedSmoothNativeScaleLocked(server)
			if err != nil {
				return err
			}
			tx, ty, err = checkedSmoothTarget(p.x, p.y, f, server)
			if err != nil {
				return err
			}
			if wayland {
				err = nativeCheckedWaylandDragTarget(tx, ty)
			} else {
				err = nativeCheckSmoothEndpoint(tx, ty)
			}
			if err != nil {
				return err
			}
			move = func() error { return nativeCheckedSmoothStep(tx, ty, "", server) }
		}
		return p.runNative(beforeMove, move, func() error {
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
				if !wayland {
					if err := nativeObservePointerEndpoint(tx, ty); err != nil {
						return err
					}
				}
				toggle := func(server DisplayServer, button string, down bool) error {
					return nativeCheckedClickToggleAt(server, button, down, i, tx, ty)
				}
				if err := runCheckedDragLocked(name, server, toggle, func() error {
					MilliSleep(5)
					return nil
				}); err != nil {
					return err
				}
			}
			return nil
		})
	})
	// A move (or even the first button of a double click) may already have
	// succeeded. Never replay any part of an admitted operation on the portal.
	if !ready && !errors.Is(err, errCheckedPointerAffinity) && wayland {
		if used, portalErr := p.tryPortal(true); used {
			return portalErr
		}
	}
	return err
}

func (p checkedClickPlan) runNative(beforeMove, move, click func() error) error {
	// A per-press ownership check is still necessary, but it comes too
	// late to prevent motion of a pointer whose button was already held.
	if beforeMove != nil {
		if err := beforeMove(); err != nil {
			return err
		}
	}
	return p.run(move, click, waitCheckedPointer, true)
}
