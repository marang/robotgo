//go:build linux && cgo

package robotgo

import (
	"math"
	"os"
	"slices"
	"testing"

	inputportal "go.izoone.com/robotgo/input/portal"
)

func TestCheckedNativeScrollPortalBoundary(t *testing.T) {
	t.Setenv(envWaylandDisplay, "robotgo-nonexistent-scroll-socket")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("WAYLAND_SOCKET", "")
	if err := os.Unsetenv("WAYLAND_SOCKET"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envDisplay, "")
	session := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)

	if err := checkedNativeScrollE(0, 0); err != nil {
		t.Fatal(err)
	}
	for _, axes := range [][2]int{{1, math.MinInt32}, {math.MinInt32, 1}} {
		if err := checkedNativeScrollE(axes[0], axes[1]); err == nil {
			t.Fatalf("accepted non-negatable portal axes %v", axes)
		}
	}
	// Even a normally fallback-eligible error may not replay submitted input.
	if checkedScrollCanFallBack(DisplayServerWayland, true, true, ErrNotSupported) {
		t.Fatal("submitted native failure eligible for replay")
	}
	if checkedScrollCanFallBack(DisplayServerWayland, false, false, errCheckedPointerAffinity) {
		t.Fatal("stale native binding eligible for fallback")
	}
	if err := checkedNativeScrollE(2, -3); err != nil {
		t.Fatal(err)
	}
	events, _ := session.snapshot()
	if !slices.Equal(events, []string{"axis:1:-2", "axis:0:3"}) {
		t.Fatalf("approved portal received %v", events)
	}
}
