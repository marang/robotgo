//go:build cgo && !linux

package robotgo

// Quartz and Win32 expose shared button state, not ownership of a specific
// press. Never move or start a press that we cannot safely release or retry.
func checkedDrag(int, int, string, *checkedSmoothMoveOptions) error { return ErrNotSupported }

func (checkedClickPlan) execute(DisplayServer) error { return ErrNotSupported }
