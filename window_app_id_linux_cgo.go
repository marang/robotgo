//go:build linux && cgo && !wayland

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

func nativeActiveWindowIdentity() (ActiveWindowIdentity, error) {
	if err := nativeX11WindowReady(); err != nil {
		return ActiveWindowIdentity{}, err
	}
	backend := x11window.NewNative(x11window.Config{
		ResolveDisplay: resolveCGOX11Display,
	})
	appID, title, err := backend.ActiveIdentity()
	if err != nil {
		return ActiveWindowIdentity{}, fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	return ActiveWindowIdentity{AppID: appID, Title: title}, nil
}
