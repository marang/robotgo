//go:build !windows && !linux && !darwin && !cgo

package robotgo

import (
	"fmt"
	"runtime"

	"go.izoone.com/robotgo/internal/windowbackend"
)

func platformPureGoWindowBackend() windowbackend.Backend {
	return nil
}

func platformPureGoWindowCapability() FeatureCapability {
	return FeatureCapability{
		Reason: ErrNotSupported.Error(),
		Notes:  "no matching Pure-Go window backend is active in this build",
	}
}

func closePureGoPlatformWindow() error { return nil }

func pureGoActiveWindowIdentity() (ActiveWindowIdentity, error) {
	return ActiveWindowIdentity{}, fmt.Errorf("%w: get active window app id on %s", ErrNotSupported, runtime.GOOS)
}
