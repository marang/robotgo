//go:build linux && !cgo

package robotgo

import (
	"errors"
	"testing"

	"go.izoone.com/robotgo/internal/windowbackend"
)

func TestPureGoX11WindowCapabilitySelection(t *testing.T) {
	t.Setenv(envDisplay, ":robotgo-test")
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envXDGSessionType, "")

	capability := pureGoWindowCapability()
	if !capability.Available || capability.Backend != featureBackendPureGoX11 {
		t.Fatalf("Pure-Go X11 window capability = %+v", capability)
	}
	if platformPureGoWindowBackend() == nil {
		t.Fatal("Pure-Go X11 window backend was not selected")
	}
}

func TestPureGoX11WindowCapabilityRejectsWaylandConflict(t *testing.T) {
	t.Setenv(envDisplay, ":robotgo-test")
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envXDGSessionType, "wayland")

	capability := pureGoWindowCapability()
	if capability.Available || capability.Backend != featureBackendPureGoX11 {
		t.Fatalf("conflicting Pure-Go X11 window capability = %+v", capability)
	}
	if platformPureGoWindowBackend() != nil {
		t.Fatal("Pure-Go X11 window backend was selected during a Wayland conflict")
	}
	if err := ActivePid(1); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("ActivePid() conflict error = %v, want ErrNotSupported", err)
	}
}

func TestTranslatePureGoWindowUnsupportedError(t *testing.T) {
	cause := errors.Join(
		windowbackend.ErrOperation,
		windowbackend.ErrUnsupported,
	)
	err := translatePureGoWindowError(cause)
	if !errors.Is(err, ErrNotSupported) ||
		!errors.Is(err, windowbackend.ErrOperation) ||
		!errors.Is(err, windowbackend.ErrUnsupported) {
		t.Fatalf("translated error = %v, want all public and internal causes", err)
	}
}

func TestPureGoWaylandCapabilitiesExposeSwayAndHyprlandWindowBackend(t *testing.T) {
	tmp := t.TempDir()
	writeFakeExecutable(t, tmp, cmdSwayMsg)
	writeFakeExecutable(t, tmp, cmdHyprCtl)

	t.Run("sway with swaymsg", func(t *testing.T) {
		t.Setenv(testEnvPath, tmp)
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "/tmp/fake-sway.sock")
		t.Setenv(envHyprlandSignature, "")
		t.Setenv(envDesktop, "sway")
		t.Setenv(envSessionDesktop, "")

		linuxCaps := GetLinuxCapabilities()
		runtimeCaps := GetRuntimeCapabilities()
		if !linuxCaps.Window.Available || linuxCaps.Window.Backend != windowBackendSway {
			t.Fatalf("GetLinuxCapabilities().Window = %+v, want available sway", linuxCaps.Window)
		}
		if !runtimeCaps.Window.Available || runtimeCaps.Window.Backend != windowBackendSway {
			t.Fatalf("GetRuntimeCapabilities().Window = %+v, want available sway", runtimeCaps.Window)
		}
	})

	t.Run("hyprland with hyprctl", func(t *testing.T) {
		t.Setenv(testEnvPath, tmp)
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "")
		t.Setenv(envHyprlandSignature, "fake-sig")
		t.Setenv(envDesktop, "Hyprland")
		t.Setenv(envSessionDesktop, "")

		runtimeCaps := GetRuntimeCapabilities()
		if !runtimeCaps.Window.Available || runtimeCaps.Window.Backend != windowBackendHypr {
			t.Fatalf("GetRuntimeCapabilities().Window = %+v, want available hyprland", runtimeCaps.Window)
		}
	})

	t.Run("unsupported compositor remains unavailable", func(t *testing.T) {
		t.Setenv(testEnvPath, tmp)
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "")
		t.Setenv(envHyprlandSignature, "")
		t.Setenv(envDesktop, "GNOME")
		t.Setenv(envSessionDesktop, "")

		runtimeCaps := GetRuntimeCapabilities()
		if runtimeCaps.Window.Available {
			t.Fatalf("GetRuntimeCapabilities().Window on GNOME = %+v, want unavailable", runtimeCaps.Window)
		}
	})
}
