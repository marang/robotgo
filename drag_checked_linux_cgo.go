//go:build cgo && linux

package robotgo

func checkedDrag(x, y int, button string, smooth *checkedSmoothMoveOptions) error {
	unlock := lockLinuxMouse()
	defer unlock()
	server := selectedDisplayServer()
	if server == DisplayServerX11 {
		return errCheckedX11ButtonOwnership
	}
	if activeMouseHoldLocked(button) || checkedPortalPressBlocked(button) {
		return ErrInputOwnership
	}
	if server != DisplayServerWayland {
		return ErrNotSupported
	}
	_, err := runCheckedNativePointerOperation(server, func() error {
		if smooth != nil {
			return errWaylandAbsoluteSmoothing
		}
		tx, ty, err := checkedWaylandButtonTargetLocked(x, y)
		if err != nil {
			return err
		}
		return runCheckedDragLocked(button, server, nativeCheckedDragToggle, func() error {
			return nativeCheckedWaylandMove(tx, ty)
		})
	})
	// No portal fallback for drag: a portal cannot atomically acquire an unheld button.
	return err
}

func checkedWaylandButtonTargetLocked(x, y int) (int, int, error) {
	scale, err := checkedSmoothNativeScaleLocked(DisplayServerWayland)
	if err != nil {
		return 0, 0, err
	}
	tx, ty, err := checkedSmoothTarget(x, y, scale, DisplayServerWayland)
	if err != nil {
		return 0, 0, err
	}
	return tx, ty, nativeCheckedWaylandDragTarget(tx, ty)
}
