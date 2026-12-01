//go:build !cgo

package robotgo

func (p checkedClickPlan) execute(server DisplayServer) error {
	if resolvePureGoInputBackend() != nil {
		return errPureGoButtonOwnership
	}
	if checkedPortalPressBlocked(p.button) {
		return ErrInputOwnership
	}
	if server == DisplayServerWayland {
		if used, err := p.tryPortal(false); used {
			return err
		}
	}
	return ErrNotSupported
}

func (p checkedScrollRequest) execute() error {
	if err := checkedScrollAxes(p.x, p.y); err != nil {
		return err
	}
	s := scrollSelector(selectedDisplayServer())
	if err := s.check(); err != nil {
		return err
	}
	receipt := currentScrollPortalReceipt(s)
	backend := resolvePureGoInputBackend()
	if backend == nil {
		if s.server == DisplayServerWayland {
			if used, err := p.tryPortal(s, receipt); used {
				return err
			}
		}
		return ErrNotSupported
	}
	// Dedicated wheel events do not borrow pointer buttons. XTEST pulses do,
	// so its adapter deliberately does not implement this capability.
	wheel, ok := backend.(interface{ checkedWheel(int, int) error })
	if !ok {
		return ErrNotSupported
	}
	return p.run(func() error {
		if err := s.check(); err != nil {
			return err
		}
		return wheel.checkedWheel(p.x, p.y)
	}, waitCheckedPointer)
}
