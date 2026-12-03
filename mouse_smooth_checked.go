package robotgo

import (
	"errors"
	"math"
)

type checkedSmoothMoveOptions struct {
	low, high float64
	postDelay int
}

func parseCheckedSmoothMove(args []interface{}, mouseDelay int) (checkedSmoothMoveOptions, error) {
	low, high, extra, ok := parseSmoothMoveArguments(args)
	// All three Pure-Go smooth backends use the same per-step ceiling.
	const maxStepDelayMS = 10_000
	if !ok || high > maxStepDelayMS {
		return checkedSmoothMoveOptions{}, errors.New("robotgo: invalid smooth movement options (expected 0..10000 ms step delays and optional non-negative integer post-delay)")
	}
	if mouseDelay < 0 || mouseDelay > math.MaxInt-extra || !checkedMouseWait(mouseDelay+extra) {
		return checkedSmoothMoveOptions{}, errors.New("robotgo: smooth movement post-delay is not representable")
	}
	return checkedSmoothMoveOptions{low: low, high: high, postDelay: mouseDelay + extra}, nil
}

// MoveSmoothE moves to an absolute point, stopping on the first backend failure.
// Options are low/high per-step delays in milliseconds (float64) and an optional
// extra post-delay in milliseconds (int). Absolute smoothing returns
// ErrNotSupported on Wayland without an observed origin bound to the
// injecting compositor.
func MoveSmoothE(x, y int, args ...interface{}) error {
	return checkedSmoothMove(x, y, false, args, currentMouseDelay(), platformSmoothMove, MilliSleep)
}

// MoveSmoothRelativeE moves smoothly by a signed delta. It uses native relative
// motion where available, otherwise the selected backend must observe the start.
func MoveSmoothRelativeE(x, y int, args ...interface{}) error {
	return checkedSmoothMove(x, y, true, args, currentMouseDelay(), platformSmoothMove, MilliSleep)
}

func checkedSmoothMove(x, y int, relative bool, args []interface{}, mouseDelay int,
	move func(int, int, bool, checkedSmoothMoveOptions) error, wait func(int),
) error {
	options, err := parseCheckedSmoothMove(args, mouseDelay)
	if err != nil {
		return err
	}
	if err := move(x, y, relative, options); err != nil {
		return err
	}
	wait(options.postDelay)
	return nil
}
