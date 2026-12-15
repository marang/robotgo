//go:build linux && cgo

package robotgo

import (
	"fmt"
	"os"

	"go.izoone.com/robotgo/internal/x11window"
)

var cgoX11WindowBackend = x11window.NewNative(x11window.Config{
	ResolveDisplay: resolveCGOX11Display,
})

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
	if selectedDisplayServer() != DisplayServerX11 {
		return ActiveWindowIdentity{}, fmt.Errorf("%w: no X11 display server is selected", ErrNotSupported)
	}
	if nativeX11BackendCompiled() {
		if err := nativeX11WindowReady(); err != nil {
			return ActiveWindowIdentity{}, err
		}
	}
	appID, title, err := cgoX11WindowBackend.ActiveIdentity()
	if err != nil {
		return ActiveWindowIdentity{}, fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	return ActiveWindowIdentity{AppID: appID, Title: title}, nil
}
