//go:build windows && !cgo

package robotgo

import (
	"fmt"
	"runtime"

	"go.izoone.com/robotgo/internal/windowbackend"
	"go.izoone.com/robotgo/internal/windowswindow"
)

var pureGoWindowsWindowBackend = windowswindow.NewNative()

func platformPureGoWindowBackend() windowbackend.Backend {
	return pureGoWindowsWindowBackend
}

func platformPureGoWindowCapability() FeatureCapability {
	return FeatureCapability{
		Available: true,
		Backend:   featureBackendPureGoWindows,
		Reason:    "Pure-Go Win32 window introspection and control are available",
		Notes:     "PID targets prefer visible unowned top-level windows; Windows foreground-activation policy still applies",
	}
}

func closePureGoPlatformWindow() error { return nil }

func pureGoActiveWindowIdentity() (ActiveWindowIdentity, error) {
	return ActiveWindowIdentity{}, fmt.Errorf("%w: get active window app id on %s", ErrNotSupported, runtime.GOOS)
}
