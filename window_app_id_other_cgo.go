//go:build (!linux || wayland) && cgo

package robotgo

import (
	"fmt"
	"runtime"
)

func nativeActiveWindowIdentity() (ActiveWindowIdentity, error) {
	return ActiveWindowIdentity{}, fmt.Errorf("%w: get active window app id on %s", ErrNotSupported, runtime.GOOS)
}
