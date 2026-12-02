//go:build !cgo && ((darwin && !ios) || windows)

package robotgo

// AlertE shows a native dialog and distinguishes user rejection from a
// backend failure. On Windows the presence of a cancel label selects the
// two-button dialog, but the button captions are supplied by Windows.
// Dismissing a Windows OK-only dialog with Escape also yields true; use
// two buttons for a confirmation where rejection must be distinguishable.
func AlertE(title, message string, args ...string) (bool, error) {
	return checkedDesktopAlert(title, message, args, showPureGoNativeAlert)
}
