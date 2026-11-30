package robotgo

import (
	"context"
	"errors"
	"fmt"

	inputportal "go.izoone.com/robotgo/input/portal"
)

// Only the retained portal session can send transitions on this virtual
// device. Observe all package button transitions (including legacy Toggle)
// under its operation lease, so a composite never releases a pre-existing hold.
// A failed press may have reached the service: keep that button unavailable
// until a confirmed release or a change of session.
type leasedButtonObserver struct {
	remoteDesktopInputSession
	buttons map[int32]bool
}

func (s leasedButtonObserver) PointerButton(ctx context.Context, button int32, down bool) error {
	if down {
		s.buttons[button] = true
	}
	err := s.remoteDesktopInputSession.PointerButton(ctx, button, down)
	if !down && err == nil {
		delete(s.buttons, button)
	}
	return err
}

var portalObservedButtons struct {
	generation uint64
	held       map[int32]bool
}

func observeLeasedButtons(s remoteDesktopInputSession, generation uint64) leasedButtonObserver {
	if portalObservedButtons.generation != generation || portalObservedButtons.held == nil {
		portalObservedButtons.generation = generation
		portalObservedButtons.held = make(map[int32]bool)
	}
	return leasedButtonObserver{s, portalObservedButtons.held}
}

// Unlike legacy motion, a checked click must not send an out-of-range point
// to a compositor that could clamp it to an unintended target.
func checkedPortalTarget(streams []inputportal.Stream, x, y int) (node uint32, localX, localY float64, err error) {
	if len(streams) == 0 {
		return 0, 0, 0, inputportal.ErrScreenCastRequired
	}
	found := false
	for _, s := range streams {
		if !s.HasPosition || !s.HasSize || s.Size.Width <= 0 || s.Size.Height <= 0 {
			return 0, 0, 0, fmt.Errorf("%w: selected stream geometry is unknown", inputportal.ErrStreamNotFound)
		}
		left, top := int64(s.Position.X), int64(s.Position.Y)
		if int64(x) < left || int64(x) >= left+int64(s.Size.Width) ||
			int64(y) < top || int64(y) >= top+int64(s.Size.Height) {
			continue
		}
		if found {
			return 0, 0, 0, fmt.Errorf("%w: selected streams overlap at the pointer target", inputportal.ErrStreamNotFound)
		}
		found = true
		node, localX, localY = s.NodeID, float64(int64(x)-left), float64(int64(y)-top)
	}
	if !found {
		return 0, 0, 0, fmt.Errorf("%w: no selected stream contains the pointer target", inputportal.ErrStreamNotFound)
	}
	return node, localX, localY, nil
}

func (p checkedClickPlan) tryPortal(native bool) (bool, error) {
	if p.smooth != nil {
		// The portal exposes absolute injection, not the observed origin for
		// an absolute smooth path.
		return false, nil
	}
	return withRemoteDesktopInput(inputportal.DevicePointer, func(s remoteDesktopInputSession) error {
		button, err := portalPointerButton(p.button)
		if err != nil {
			return err
		}
		if portalObservedButtons.held[button] {
			return ErrInputOwnership
		}
		node, x, y, err := checkedPortalTarget(s.Streams(), p.x, p.y)
		if err != nil {
			return err
		}
		moveToTarget := func() error {
			return remoteDesktopEvent(func(ctx context.Context) error {
				select {
				case <-s.Closed():
					return inputportal.ErrClosed
				default:
				}
				return s.PointerMotionAbsolute(ctx, node, x, y)
			})
		}
		return p.run(moveToTarget, func() error {
			count := 1
			if p.double {
				count = 2
			}
			for i := 0; i < count; i++ {
				if i != 0 {
					if err := remoteDesktopSleep(200); err != nil {
						return err
					}
				}
				// Portal button events carry no coordinates. Restore the same
				// validated stream point after every wait, immediately before
				// each press. These are separate portal requests: other input
				// can still intervene; delivery to a window is not guaranteed.
				if err := moveToTarget(); err != nil {
					return err
				}
				downErr := remoteDesktopEvent(func(ctx context.Context) error {
					select {
					case <-s.Closed():
						return inputportal.ErrClosed
					default:
					}
					return s.PointerButton(ctx, button, true)
				})
				if !portalObservedButtons.held[button] {
					return downErr
				}
				// A dispatched down, even one whose acknowledgement failed, may
				// need release. Stay on this exact virtual device.
				upErr := remoteDesktopEvent(func(ctx context.Context) error {
					return s.PointerButton(ctx, button, false)
				})
				if upErr != nil {
					return errors.Join(downErr, fmt.Errorf("%w: portal click", ErrInputReleasePending), upErr)
				}
				if downErr != nil {
					return downErr
				}
			}
			return nil
		}, remoteDesktopSleep, native)
	})
}
