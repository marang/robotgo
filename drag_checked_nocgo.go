//go:build !cgo

package robotgo

func checkedDrag(_, _ int, button string, _ *checkedSmoothMoveOptions) error {
	if err := checkedMouseSelectorError(selectedDisplayServer()); err != nil {
		return err
	}
	if resolvePureGoInputBackend() == nil && checkedPortalPressBlocked(button) {
		return ErrInputOwnership
	}
	// The portal also has no observable drag origin. Never start a press.
	return errPureGoButtonOwnership
}
