//go:build cgo

package robotgo

import (
	"errors"
	"math"
	"runtime"
)

func checkedNativeScrollE(x, y int) error {
	return (checkedScrollRequest{x: x, y: y, repetitions: 1}).execute()
}

func checkedScrollCanFallBack(server DisplayServer, ready, submitted bool, err error) bool {
	return err != nil && !submitted && !errors.Is(err, errCheckedPointerAffinity) &&
		shouldTryRemoteDesktopAfterNative(server, ready, err)
}

func (p checkedScrollRequest) execute() error {
	server := DisplayServerUnknown
	if runtime.GOOS == "linux" {
		server = selectedDisplayServer()
	}
	s := scrollSelector(server)
	if err := s.check(); err != nil {
		return err
	}
	receipt := currentScrollPortalReceipt(s)
	var x11Name string
	if server == DisplayServerX11 && nativeX11BackendCompiled() {
		x11Name = GetXDisplayName()
		if x11Name == "" {
			x11Name = s.display
		}
	}
	beforeProbe := func() error {
		if err := s.check(); err != nil {
			return err
		}
		if server == DisplayServerX11 && nativeX11BackendCompiled() {
			target := getXDisplayNameLocked()
			if target == "" {
				target = s.display
			}
			if target != x11Name {
				return errCheckedPointerAffinity
			}
		}
		return nil
	}
	observe := p.relative && (runtime.GOOS != "linux" || server != DisplayServerWayland)
	if observe {
		if p.x < math.MinInt32 || p.x > math.MaxInt32 || p.y < math.MinInt32 || p.y > math.MaxInt32 {
			return errors.New("robotgo: relative scroll exceeds native range")
		}
	} else {
		if err := checkedScrollAxes(p.x, p.y); err != nil {
			return err
		}
		if p.x == 0 && p.y == 0 {
			return p.run(func() error { return nil }, waitCheckedPointer)
		}
	}
	// Each delivery holds the mouse and native display leases. Inter-pulse
	// waits hold neither; cleanup/replacement invalidates the generation and
	// the next pulse must fail without opening a new device.
	var generation uint64
	var fallback bool
	x, y := p.x, p.y
	err := p.run(func() error {
		unlock := lockLinuxMouse()
		defer unlock()
		var submitted bool
		event := func() error {
			if err := beforeProbe(); err != nil {
				return errors.Join(errCheckedPointerAffinity, err)
			}
			current := nativeScrollGenerationLocked(server)
			if current == 0 || (generation != 0 && current != generation) {
				return errCheckedPointerAffinity
			}
			if !checkedNativeEndpointMatchesLocked(server) {
				return errCheckedPointerAffinity
			}
			if observe && generation == 0 {
				var err error
				x, y, err = checkedRelativeScrollAxesLocked(server, x, y)
				if err != nil {
					return err
				}
			}
			if err := checkedScrollAxes(x, y); err != nil {
				return err
			}
			if err := s.check(); err != nil {
				return errors.Join(errCheckedPointerAffinity, err)
			}
			var err error
			submitted, err = nativeCheckedScroll(server, x, y)
			if err == nil {
				generation = current
			}
			return err
		}
		if generation != 0 {
			unlockDisplay := lockNativeMouseDisplay(server)
			defer unlockDisplay()
			return event()
		}
		if err := s.check(); err != nil {
			return err
		}
		ready, err := runCheckedNativePointerOperationAfter(server, beforeProbe, event)
		fallback = checkedScrollCanFallBack(server, ready, submitted, err)
		return err
	}, waitCheckedPointer)
	if fallback {
		if used, portalErr := p.tryPortal(s, receipt); used {
			return portalErr
		}
	}
	return err
}
