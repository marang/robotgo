//go:build linux && cgo

package robotgo

import (
	"errors"
	"testing"
)

func TestNativeActiveWindowIdentityRefusesWaylandAndFailsClosedOnUnreachableX11(t *testing.T) {
	t.Run("wayland session refuses X11 active window query", func(t *testing.T) {
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, ":0")
		t.Setenv(envLinuxSessionType, "wayland")
		if got, err := nativeActiveWindowIdentity(); !errors.Is(err, ErrNotSupported) || got != (ActiveWindowIdentity{}) {
			t.Fatalf("nativeActiveWindowIdentity() in Wayland session = %+v, %v; want ErrNotSupported", got, err)
		}
	})

	t.Run("x11 session with unreachable display fails closed in both default and wayland builds", func(t *testing.T) {
		t.Setenv(envWaylandDisplay, "")
		t.Setenv(envLinuxSessionType, "x11")
		t.Setenv(envDisplay, ":65534")
		got, err := nativeActiveWindowIdentity()
		if err == nil || got != (ActiveWindowIdentity{}) {
			t.Fatalf("nativeActiveWindowIdentity() on unreachable display = %+v, %v; want error", got, err)
		}
		if !nativeX11BackendCompiled() && !errors.Is(err, errWindowIdentityUnavailable) {
			t.Fatalf("wayland-tagged X11 nativeActiveWindowIdentity() error = %v, want errWindowIdentityUnavailable (not stub ErrNotSupported)", err)
		}
	})
}
