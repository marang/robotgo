//go:build !linux && cgo

package robotgo

import (
	"fmt"
	"runtime"
)

func nativeActiveWindowAppID() (string, error) {
	return "", fmt.Errorf("%w: get active window app id on %s", ErrNotSupported, runtime.GOOS)
}
