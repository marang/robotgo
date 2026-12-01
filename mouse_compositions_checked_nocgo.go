//go:build !cgo

package robotgo

func (p checkedClickPlan) execute(server DisplayServer) error {
	backend, err := resolvePureGoCheckedButtons()
	if err != nil {
		return err
	}
	if checkedPortalPressBlocked(p.button) {
		return ErrInputOwnership
	}
	if backend == nil {
		if server == DisplayServerWayland {
			if used, err := p.tryPortal(false); used {
				return err
			}
		}
		return ErrNotSupported
	}
	return backend.checkedMoveClick(p)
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
	backend, err := resolvePureGoCheckedButtons()
	if err != nil {
		return err
	}
	if backend == nil {
		if s.server == DisplayServerWayland {
			if used, err := p.tryPortal(s, receipt); used {
				return err
			}
		}
		return ErrNotSupported
	}
	return p.run(func() error {
		if err := s.check(); err != nil {
			return err
		}
		return backend.Scroll(p.x, p.y)
	}, waitCheckedPointer)
}
