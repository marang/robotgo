package robotgo

import "fmt"

// DragE presses a previously unheld button, moves to (x, y), and releases
// that button even if movement fails. It defaults to left; right and center
// (or middle) are also supported. Shared X11, Windows and macOS input
// returns ErrNotSupported before pressing. ErrInputReleasePending means a
// matching MouseUp or backend close can retry on the original owned device.
func DragE(x, y int, args ...string) error {
	if len(args) > 1 {
		return fmt.Errorf("robotgo: DragE accepts at most one button")
	}
	button := "left"
	if len(args) == 1 {
		switch args[0] {
		case "", "left":
		case "center", "middle":
			button = "center"
		case "right":
			button = "right"
		default:
			return fmt.Errorf("robotgo: invalid drag button %q", args[0])
		}
	}
	delay := currentMouseDelay()
	if !checkedMouseWait(delay) {
		return fmt.Errorf("robotgo: invalid drag delay %d", delay)
	}
	if err := checkedDrag(x, y, button, nil); err != nil {
		return err
	}
	MilliSleep(delay)
	return nil
}

// DragSmoothE is the checked smooth left-button drag API. It accepts the
// same timing options as MoveSmoothE. No current backend can complete it:
// either the absolute smooth start or button ownership is unverifiable.
func DragSmoothE(x, y int, args ...interface{}) error {
	options, err := parseCheckedSmoothMove(args, currentMouseDelay())
	if err != nil {
		return err
	}
	if err := checkedDrag(x, y, "left", &options); err != nil {
		return err
	}
	MilliSleep(options.postDelay)
	return nil
}
