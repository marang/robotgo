//go:build !linux

package robotgo

func waylandLocationSelected() bool             { return false }
func waylandPointerLocation() (int, int, error) { return 0, 0, ErrNotSupported }
