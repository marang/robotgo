//go:build cgo && linux && x11integration && !wayland

package robotgo_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"go.izoone.com/robotgo"
)

// Only the private server gets an independently held button or a legacy click.
func TestNativeX11CheckedButtons(t *testing.T) {
	privatePointerServer(t, func(h *x11InputHarness) {
		x, y := x11WindowX+10, x11WindowY+10
		if err := robotgo.MoveE(x, y); err != nil {
			t.Fatal(err)
		}
		// Drain the setup motion only after the observer has crossed a server
		// round trip; PollForEvent alone can race the incoming MotionNotify.
		h.conn.Sync()
		h.drainEvents()

		// An explicit X11 target is subject to the same restriction even with
		// no DISPLAY in the environment. The observer retains its own connection.
		if err := robotgo.SetXDisplayName(os.Getenv("DISPLAY")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := robotgo.SetXDisplayName(""); err != nil {
				t.Error(err)
			}
		})
		t.Setenv("DISPLAY", "")
		for _, held := range []bool{false, true} {
			func() {
				if held {
					h.fakeButton(1, true)
					defer h.fakeButton(1, false)
					assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 1}})
				}
				before := h.inputState()
				for _, tc := range []struct {
					name string
					run  func() error
				}{
					{"DragE", func() error { return robotgo.DragE(x+5, y+1) }},
					{"DragSmoothE", func() error { return robotgo.DragSmoothE(x+5, y+1, 0.0, 0.0, 0) }},
					{"MoveClickE", func() error { return robotgo.MoveClickE(x+5, y+1, "right") }},
					{"MovesClickE", func() error { return robotgo.MovesClickE(x+5, y+1, "left", true) }},
					{"MoveClickE/wheel", func() error { return robotgo.MoveClickE(x+5, y+1, "wheelUp") }},
					{"ScrollSmoothE/zero", func() error { return robotgo.ScrollSmoothE(0, 1, 0) }},
					{"ScrollRelativeE/zero", func() error { return robotgo.ScrollRelativeE(0, 0, 0) }},
				} {
					err := tc.run()
					if !errors.Is(err, robotgo.ErrNotSupported) || errors.Is(err, robotgo.ErrInputReleasePending) {
						t.Fatalf("%s (held=%t): %v", tc.name, held, err)
					}
				}
				assertX11InputStateEqual(t, before, h.inputState())
				h.assertNoInputEvent("unsupported checked button composites", 50*time.Millisecond)
			}()
		}
		assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{button: 1}})
		if err := robotgo.MouseUp("left"); !errors.Is(err, robotgo.ErrInputOwnership) {
			t.Fatalf("rejected action must not register a hold: %v", err)
		}
		if err := robotgo.ClickE("right"); err != nil {
			t.Fatalf("legacy click: %v", err)
		}
		assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{
			{pressed: true, button: 3}, {button: 3},
		})
		if err := robotgo.ScrollE(0, 1, 0); err != nil {
			t.Fatalf("legacy scroll: %v", err)
		}
		if err := robotgo.ScrollImmediateE(0, -1); err != nil {
			t.Fatalf("legacy immediate scroll: %v", err)
		}
		assertButtonEvents(t, h.waitForButtonEvents(4), []x11ButtonEvent{
			{pressed: true, button: 4}, {button: 4}, {pressed: true, button: 5}, {button: 5},
		})
		robotgo.DragSmooth(x+2, y+1, 0.0, 0.0, 0)
		assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: 1}, {button: 1}})
		assertPointerLocation(t, h, x+2, y+1)
	})
}
