package robotgo

import (
	"context"
	"fmt"
	"os"
	"runtime"

	inputportal "go.izoone.com/robotgo/input/portal"
)

type checkedScrollRequest struct {
	x, y, repetitions, delay, interval, tail int
	relative                                 bool
}

func (p checkedScrollRequest) run(send func() error, wait func(int) error) error {
	for range p.repetitions {
		if err := send(); err != nil {
			return err
		}
		if err := wait(p.delay); err != nil {
			return err
		}
		if err := wait(p.interval); err != nil {
			return err
		}
	}
	return wait(p.tail)
}

// Keep selector checks separate from backend readiness. A changed selector
// must never open another display just to discover that it changed.
type checkedScrollSelector struct {
	server                                            DisplayServer
	display, runtimeDir, wayland, sessionType, socket string
	inherited                                         bool
}

func scrollSelector(server DisplayServer) checkedScrollSelector {
	s := checkedScrollSelector{server: server}
	if runtime.GOOS == "linux" {
		s.display, s.wayland = os.Getenv(envDisplay), os.Getenv(envWaylandDisplay)
		s.runtimeDir, s.sessionType = os.Getenv(checkedPointerRuntimeDir), os.Getenv(checkedPointerSessionType)
		s.socket, s.inherited = os.LookupEnv(checkedPointerWaylandSocket)
	}
	return s
}

func (s checkedScrollSelector) check() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	detected := DetectDisplayServer()
	if s != scrollSelector(s.server) || (detected != DisplayServerUnknown && detected != s.server) {
		return fmt.Errorf("%w: scroll target changed", ErrNotSupported)
	}
	return checkedMouseSelectorError(s.server)
}

type scrollPortalReceipt struct {
	active     bool
	generation uint64
}

func currentScrollPortalReceipt(s checkedScrollSelector) scrollPortalReceipt {
	if s.server != DisplayServerWayland {
		return scrollPortalReceipt{}
	}
	remoteDesktopInputState.RLock()
	defer remoteDesktopInputState.RUnlock()
	return scrollPortalReceipt{active: remoteDesktopInputState.session != nil, generation: remoteDesktopInputState.generation}
}

func (p checkedScrollRequest) tryPortal(s checkedScrollSelector, receipt scrollPortalReceipt) (bool, error) {
	if !receipt.active {
		return false, nil
	}
	if err := checkedScrollAxes(p.x, p.y); err != nil {
		return true, err
	}
	used, _, err := withRemoteDesktopInputLease(inputportal.DevicePointer, &receipt.generation, func(session remoteDesktopInputSession, _ uint64) error {
		axis := func(which inputportal.PointerAxis, value int) error {
			if value == 0 {
				return nil
			}
			if err := s.check(); err != nil {
				return err
			}
			select {
			case <-session.Closed():
				return inputportal.ErrClosed
			default:
			}
			return remoteDesktopEvent(func(ctx context.Context) error {
				return session.PointerAxisDiscrete(ctx, which, int32(-value))
			})
		}
		return p.run(func() error {
			if err := axis(inputportal.PointerAxisHorizontal, p.x); err != nil {
				return err
			}
			return axis(inputportal.PointerAxisVertical, p.y)
		}, remoteDesktopSleep)
	})
	return used, err
}
