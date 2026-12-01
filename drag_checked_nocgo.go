//go:build !cgo

package robotgo

import "fmt"

func checkedDrag(x, y int, button string, smooth *checkedSmoothMoveOptions) error {
	if err := checkedMouseSelectorError(selectedDisplayServer()); err != nil {
		return err
	}
	backend, err := resolvePureGoCheckedButtons()
	if err != nil {
		return err
	}
	if checkedPortalPressBlocked(button) {
		return ErrInputOwnership
	}
	if backend == nil {
		// The portal tracks this virtual device's button requests, but does
		// not report the seat's initial pointer position or button state.
		// Do not begin a drag at an unverified origin or disturb X11 holds.
		return fmt.Errorf("%w: no ownership-tracked drag backend", ErrNotSupported)
	}
	return backend.checkedDrag(x, y, button, smooth)
}
