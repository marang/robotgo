//go:build !cgo && !linux && (!darwin || ios) && !windows

package robotgo

// AlertE reports that this platform has no dialog backend.
func AlertE(string, string, ...string) (bool, error) { return false, ErrNotSupported }
