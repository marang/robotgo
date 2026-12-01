//go:build !cgo

package robotgo

import (
	"errors"
	"slices"
	"testing"
)

// A zero-value platform adapter has no native service. A regression must fail
// the test, not connect to a real desktop.
func assertPureGoDesktopButtonRefusal(t *testing.T, backend pureGoInputBackend) {
	t.Helper()
	zeroInputDelays(t)
	t.Setenv(envDisplay, "")
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envXDGSessionType, "")
	installFakePureGoInputBackend(t, backend)
	if _, ok := backend.(interface{ checkedWheel(int, int) error }); !ok {
		t.Fatal("expected a dedicated wheel-event backend")
	}
	for _, run := range []func() error{
		func() error { return DragE(4, 5, "middle") },
		func() error { return DragSmoothE(4, 5, 0.0, 0.0, 0) },
		func() error { return MoveClickE(4, 5, "right") },
		func() error { return MovesClickE(4, 5, "left", true) },
	} {
		if err := run(); !errors.Is(err, ErrNotSupported) {
			t.Errorf("shared desktop button action: %v, want ErrNotSupported", err)
		}
	}
}

func TestPureGoSharedDesktopRefusesButtonCompositesButKeepsWheelAndMotion(t *testing.T) {
	b := &fakePureGoInputBackend{}
	assertPureGoDesktopButtonRefusal(t, b)
	if len(b.calls) != 0 {
		t.Fatalf("rejected buttons reached the native backend: %v", b.calls)
	}
	for _, run := range []func() error{
		func() error { return ScrollRelativeE(2, -3, 0) },
		func() error { return ScrollSmoothE(1, 2, 0) },
		func() error { return MoveSmoothE(4, 5, 0.0, 0.0, 0) },
		func() error { return ScrollImmediateE(-1, 2) },
	} {
		if err := run(); err != nil {
			t.Fatal(err)
		}
	}
	DragSmooth(4, 5, 0.0, 0.0, 0)
	if want := []string{"scroll:2:-3", "scroll:0:1", "scroll:0:1", "smooth:4:5:false:0:0", "scroll:-1:2", "drag:4:5:0:0"}; !slices.Equal(b.calls, want) {
		t.Fatalf("independent wheel/motion/legacy dispatch = %v; want %v", b.calls, want)
	}
}
