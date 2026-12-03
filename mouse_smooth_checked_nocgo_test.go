//go:build !cgo

package robotgo

import (
	"errors"
	"runtime"
	"slices"
	"testing"
)

func TestCheckedSmoothUsesOneSelectedPureGoBackend(t *testing.T) {
	backend := &fakePureGoInputBackend{operationErr: ErrPermissionDenied}
	installFakePureGoInputBackend(t, backend)
	for _, op := range []func(int, int, ...interface{}) error{MoveSmoothE, MoveSmoothRelativeE} {
		if err := op(2, -3, 0.0, 0.0, 0); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("backend error: %v", err)
		}
	}
	if !slices.Equal(backend.calls, []string{"smooth:2:-3:false:0:0", "smooth:2:-3:true:0:0"}) {
		t.Fatalf("cross-backend retry or changed motion: %v", backend.calls)
	}
}

func TestCheckedSmoothRejectsPureGoX11WithInheritedWaylandSocket(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux session selection")
	}
	t.Setenv("DISPLAY", ":robotgo-test")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("XDG_SESSION_TYPE", "")
	backend := &fakePureGoInputBackend{}
	installFakePureGoInputBackend(t, backend)
	for _, socket := range []string{"5", ""} {
		t.Setenv("WAYLAND_SOCKET", socket)
		if err := MoveSmoothRelativeE(1, 0); !errors.Is(err, ErrNotSupported) || len(backend.calls) != 0 {
			t.Fatalf("WAYLAND_SOCKET=%q: mixed session dispatch: calls=%v err=%v", socket, backend.calls, err)
		}
	}
}
