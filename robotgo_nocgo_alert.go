//go:build !cgo && !linux

package robotgo

// Alert returns true for a native default-button result. Use AlertE to
// distinguish a native rejection from a backend failure.
func Alert(title, msg string, args ...string) bool {
	accepted, _ := AlertE(title, msg, args...)
	return accepted
}
