//go:build !cgo && !linux && !darwin && !windows

package robotgo

// AlertE reports that this platform has no dialog backend.
func AlertE(string, string, ...string) (bool, error) { return false, ErrNotSupported }
