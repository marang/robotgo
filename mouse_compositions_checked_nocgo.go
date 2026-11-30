//go:build !cgo

package robotgo

func (p checkedClickPlan) execute(server DisplayServer) error {
	if checkedPortalPressBlocked(p.button) {
		return ErrInputOwnership
	}
	backend := resolvePureGoInputBackend()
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
	backend := resolvePureGoInputBackend()
	if backend == nil {
		if s.server == DisplayServerWayland {
			if used, err := p.tryPortal(s, receipt); used {
				return err
			}
		}
		return ErrNotSupported
	}
	if leased, ok := backend.(interface {
		checkedScroll(checkedScrollRequest, checkedScrollSelector) error
	}); ok {
		return leased.checkedScroll(p, s)
	}
	return p.run(func() error {
		if err := s.check(); err != nil {
			return err
		}
		return backend.Scroll(p.x, p.y)
	}, waitCheckedPointer)
}
