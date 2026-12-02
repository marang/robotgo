package robotgo

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	nativeAlertAccepted = 0
	nativeAlertRejected = 1
	nativeAlertFailed   = -1
)

func nativeAlertResult(status int) (bool, error) {
	switch status {
	case nativeAlertAccepted:
		return true, nil
	case nativeAlertRejected:
		return false, nil
	default:
		return false, fmt.Errorf("native alert backend failed with status %d", status)
	}
}

func checkedDesktopAlert(title, message string, args []string, show func(string, string, string, string) (bool, error)) (bool, error) {
	accept, cancel := alertArgs(args...)
	// Native strings must round-trip literally. Do not include dialog content
	// in errors, and keep ignoring surplus arguments as the public API does.
	for _, s := range [...]string{title, message, accept, cancel} {
		if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
			return false, errors.New("robotgo: dialog text must be valid UTF-8 without NUL")
		}
	}
	return show(title, message, accept, cancel)
}
