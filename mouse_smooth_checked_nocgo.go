//go:build !cgo

package robotgo

import (
	"errors"
	"math"
	"runtime"
)

func platformSmoothMove(x, y int, relative bool, options checkedSmoothMoveOptions) error {
	if err := checkedMouseSelectorError(selectedDisplayServer()); err != nil {
		return err
	}
	lo, hi := int64(math.MinInt32), int64(math.MaxInt32)
	switch runtime.GOOS {
	case "linux":
		// XTEST is the only Pure-Go Linux smooth backend.
		lo, hi = math.MinInt16, math.MaxInt16
	case "darwin":
		// CoreGraphics receives its integral coordinates as doubles.
		lo, hi = -(1 << 53), 1<<53
	}
	if int64(x) < lo || int64(x) > hi || int64(y) < lo || int64(y) > hi {
		return errors.New("robotgo: smooth pointer coordinates exceed the backend range")
	}
	// Refusing an unavailable target must not close a deselected backend:
	// its guardian may still own keys/buttons that the caller must release.
	backend := resolvePureGoInputBackend()
	if backend == nil {
		return ErrNotSupported
	}
	return checkedPureGoSmooth(backend, x, y, relative, options)
}

func checkedPureGoSmooth(backend pureGoInputBackend, x, y int, relative bool, options checkedSmoothMoveOptions) error {
	if exact, ok := backend.(interface {
		checkedSmooth(int, int, bool, float64, float64) error
	}); ok {
		return exact.checkedSmooth(x, y, relative, options.low, options.high)
	}
	return backend.MoveSmooth(x, y, relative, options.low, options.high)
}
