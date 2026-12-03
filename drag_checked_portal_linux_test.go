package robotgo

import (
	"errors"
	"testing"

	inputportal "go.izoone.com/robotgo/input/portal"
)

func TestCheckedDragRefusesUnobservedPortalOrigin(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "no-virtual-pointer")
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	s := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	for _, drag := range []func() error{
		func() error { return DragE(10, 20, "right") },
		func() error { return DragSmoothE(10, 20, 0.0, 0.0, 0) },
	} {
		if err := drag(); !errors.Is(err, ErrNotSupported) {
			t.Fatal(err)
		}
	}
	if len(s.events) != 0 || s.closed != 0 {
		t.Fatalf("unexpected portal activity: %v, closes %d", s.events, s.closed)
	}
}
