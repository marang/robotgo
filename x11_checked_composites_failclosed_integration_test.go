//go:build linux && !cgo && x11integration && !wayland

package robotgo_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"go.izoone.com/robotgo"
)

func TestPureGoX11CheckedButtonCompositesFailClosed(t *testing.T) {
	privatePointerServer(t, func(h *x11InputHarness) {
		const x, y = x11WindowX + 12, x11WindowY + 10
		if err := xproto.WarpPointerChecked(h.conn, 0, h.root, 0, 0, 0, 0, x, y).Check(); err != nil {
			t.Fatal(err)
		}
		actions := []struct {
			name string
			run  func() error
		}{
			{"DragE", func() error { return robotgo.DragE(x+5, y+5, "right") }},
			{"DragSmoothE", func() error { return robotgo.DragSmoothE(x+5, y+5, 0.0, 0.0, 0) }},
			{"MoveClickE", func() error { return robotgo.MoveClickE(x+5, y+5, "right") }},
			{"MovesClickE", func() error { return robotgo.MovesClickE(x+5, y+5, "left", true) }},
			{"wheel click", func() error { return robotgo.MoveClickE(x+5, y+5, "wheelUp") }},
			{"ScrollSmoothE", func() error { return robotgo.ScrollSmoothE(1, 2, 0) }},
			{"ScrollRelativeE", func() error { return robotgo.ScrollRelativeE(0, -1, 0) }},
			{"zero smooth scroll", func() error { return robotgo.ScrollSmoothE(0, 1, 0) }},
			{"zero relative scroll", func() error { return robotgo.ScrollRelativeE(0, 0, 0) }},
		}
		for _, held := range []bool{false, true} {
			if held {
				// This fixture, not RobotGo, owns the second acquisition.
				h.fakeButton(1, true)
				defer h.fakeButton(1, false)
			}
			h.drainEvents()
			for _, a := range actions {
				if err := a.run(); !errors.Is(err, robotgo.ErrNotSupported) {
					t.Errorf("%s (external hold=%v): %v, want ErrNotSupported", a.name, held, err)
				}
			}
			if _, live := robotgo.X11GuardianPIDForIntegrationTest(); live {
				t.Error("checked rejection started a guardian")
			}
			p, err := xproto.QueryPointer(h.conn, h.root).Reply()
			if err != nil || p == nil || p.RootX != x || p.RootY != y || (p.Mask&xproto.ButtonMask1 != 0) != held {
				t.Fatalf("checked rejection moved the pointer or changed the fixture hold: %+v, %v", p, err)
			}
			h.assertNoInputEvent("checked rejection", 40*time.Millisecond)
		}
	})
}
