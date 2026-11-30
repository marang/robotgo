//go:build !cgo && !linux

package robotgo

// Alert returns true when the default button is chosen. Use AlertE to
// distinguish dismissal from a backend error.
func Alert(title, msg string, args ...string) bool {
	accepted, _ := AlertE(title, msg, args...)
	return accepted
}
