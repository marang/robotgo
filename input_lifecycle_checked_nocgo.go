//go:build !cgo

package robotgo

import "runtime"

// CloseWaylandInputE cancels pending Pure-Go portal I/O and reports session
// cleanup errors. It does not close unrelated X11 or native desktop input.
func CloseWaylandInputE() error {
	if runtime.GOOS != "linux" {
		return ErrNotSupported
	}
	return CloseRemoteDesktopInput()
}
