//go:build linux && cgo

package robotgo

import (
	"fmt"
	"os"

	"go.izoone.com/robotgo/internal/x11window"
)

func resolveCGOX11Display() (string, error) {
	unlock := lockNativeX11Display()
	display := getXDisplayNameLocked()
	unlock()
	if display != "" {
		return display, nil
	}
	display = os.Getenv(envDisplay)
	if display == "" {
		return "", fmt.Errorf("%w: X11 display is unset", ErrNotSupported)
	}
	return display, nil
}

func nativeActiveWindowAppID() (string, error) {
	if err := nativeX11WindowReady(); err != nil {
		return "", err
	}
	backend := x11window.NewNative(x11window.Config{
		ResolveDisplay: resolveCGOX11Display,
	})
	handle, err := backend.Active()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	appID, err := backend.AppID(handle)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	return appID, nil
}
