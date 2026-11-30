//go:build cgo && linux && x11integration && !wayland

package robotgo_test

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"go.izoone.com/robotgo"
)

// Changing the core button map and pressing a foreign button is permitted
// only on a fresh isolated Xvfb, never the calling session's display.
func TestNativeX11CheckedButtons(t *testing.T) {
	if os.Getenv(x11RequiredEnv) != "1" {
		t.Skip("requires the disposable Xvfb integration runner")
	}
	const childArg = "robotgo-private-checked-buttons-xvfb"
	if !slices.Equal(flag.Args(), []string{childArg}) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -nolisten tcp -noreset",
			os.Args[0], "-test.run=^TestNativeX11CheckedButtons$", "-test.timeout=15s", "-test.v", "--", childArg)
		dir := t.TempDir()
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TMPDIR=" + dir, "LANG=C", x11RequiredEnv + "=1"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
		cmd.WaitDelay = time.Second
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestNativeX11CheckedButtons (") {
			t.Fatalf("private Xvfb: %v\n%s", err, out)
		}
		return
	}
	h := newX11InputHarness(t)
	run := func(name string, f func(*testing.T)) {
		t.Run(name, func(sub *testing.T) {
			h.t = sub
			defer func() { h.t = t }()
			f(sub)
		})
	}
	x, y := x11WindowX+10, x11WindowY+10
	if err := robotgo.MoveE(x, y); err != nil {
		t.Fatal(err)
	}
	h.drainEvents()
	run("confined_drag_reports_missed_endpoint_and_releases", func(t *testing.T) {
		reply, err := xproto.GrabPointer(h.conn, false, h.window, 0, xproto.GrabModeAsync, xproto.GrabModeAsync, h.window, 0, xproto.TimeCurrentTime).Reply()
		if err != nil || reply == nil || reply.Status != xproto.GrabStatusSuccess {
			t.Fatalf("private pointer confinement: %v", err)
		}
		defer func() {
			if err := xproto.UngrabPointerChecked(h.conn, xproto.TimeCurrentTime).Check(); err != nil {
				t.Error(err)
			}
		}()
		// This pixel exists on the root display, but the live grab clips the submitted position.
		err = robotgo.DragE(x11WindowX-1, y, "right")
		state := h.inputState()
		if err == nil || errors.Is(err, robotgo.ErrInputReleasePending) || state.pointerX == x11WindowX-1 || state.pointerMask&xproto.ButtonMask3 != 0 {
			t.Fatalf("clipped drag: err=%v final_x=%d mask=%x", err, state.pointerX, state.pointerMask)
		}
	})
	h.drainEvents()
	original, err := xproto.GetPointerMapping(h.conn).Reply()
	if err != nil || original == nil || len(original.Map) < 5 {
		t.Fatalf("read fixture button map: %v", err)
	}
	setMap := func(m []byte) {
		t.Helper()
		r, err := xproto.SetPointerMapping(h.conn, byte(len(m)), m).Reply()
		if err != nil || r == nil || r.Status != xproto.MappingStatusSuccess {
			t.Fatalf("set fixture button map: %v %v", r, err)
		}
	}
	swapped := slices.Clone(original.Map)
	swapped[0], swapped[2] = swapped[2], swapped[0]
	swappedWheel := slices.Clone(original.Map)
	swappedWheel[3], swappedWheel[4] = swappedWheel[4], swappedWheel[3]
	actions := []struct {
		name string
		run  func() error
	}{
		{"MoveClickE", func() error { return robotgo.MoveClickE(x+2, y+1, "left") }},
		{"DragE", func() error { return robotgo.DragE(x+2, y+1, "left") }},
	}
	for _, action := range actions {
		run(action.name+"_remapped", func(t *testing.T) {
			setMap(swapped)
			defer setMap(original.Map)
			h.fakeButton(1, true) // Physical 1 now holds logical 3.
			defer h.fakeButton(1, false)
			assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 3}})
			err := action.run()
			state := h.inputState()
			if !errors.Is(err, robotgo.ErrNotSupported) || state.pointerMask&xproto.ButtonMask3 == 0 {
				t.Fatalf("remapped action=%v, foreign logical button still held=%t", err, state.pointerMask&xproto.ButtonMask3 != 0)
			}
			h.assertNoInputEvent("rejected remapped action", 30*time.Millisecond)
		})
		h.drainEvents()
		run(action.name+"_held", func(t *testing.T) {
			h.fakeButton(1, true)
			defer h.fakeButton(1, false)
			h.waitForButtonEvents(1)
			if err := action.run(); !errors.Is(err, robotgo.ErrInputOwnership) || h.inputState().pointerMask&xproto.ButtonMask1 == 0 {
				t.Fatalf("externally held logical left: %v", err)
			}
			h.assertNoInputEvent("rejected held action", 30*time.Millisecond)
		})
		h.drainEvents()
	}
	for _, wheel := range []struct {
		name string
		wire xproto.Button
		mask uint16
	}{{"wheelUp", 4, xproto.ButtonMask4}, {"wheelDown", 5, xproto.ButtonMask5}} {
		run(wheel.name+"_wire_identity", func(t *testing.T) {
			click := func() error { return robotgo.MoveClickE(x+int(wheel.wire), y, wheel.name) }
			setMap(swappedWheel)
			defer setMap(original.Map)
			if err := click(); !errors.Is(err, robotgo.ErrNotSupported) {
				t.Fatalf("remapped wheel: %v", err)
			}
			h.assertNoInputEvent("no move before wheel mapping rejection", 30*time.Millisecond)
			setMap(original.Map)
			func() {
				h.fakeButton(byte(wheel.wire), true)
				defer h.fakeButton(byte(wheel.wire), false)
				h.waitForButtonEvents(1)
				if err := click(); !errors.Is(err, robotgo.ErrInputOwnership) || h.inputState().pointerMask&wheel.mask == 0 {
					t.Fatalf("changed foreign wheel hold: %v", err)
				}
				h.assertNoInputEvent("no move before wheel hold rejection", 30*time.Millisecond)
			}()
			h.waitForButtonEvents(1)
			if err := click(); err != nil {
				t.Fatalf("available wheel: %v", err)
			}
			assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: wheel.wire}, {button: wheel.wire}})
		})
	}
	for _, dispatch := range []struct {
		button  string
		changed []byte
		dx      int
	}{{"left", swapped, x11WindowX + 21}, {"wheelUp", swappedWheel, x11WindowX + 23}} {
		run(dispatch.button+"_rechecks_after_owned_motion", func(t *testing.T) {
			cfg := robotgo.GetRuntimeConfig()
			delayed := cfg
			delayed.MouseDelay = 300
			if err := robotgo.SetRuntimeConfig(delayed); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := robotgo.SetRuntimeConfig(cfg); err != nil {
					t.Error(err)
				}
			}()
			dx, dy := dispatch.dx, x11WindowY+22
			waitMotion := func(x, y int) {
				h.waitForEvent("fixture pointer motion", func(ev xgb.Event) bool {
					m, ok := ev.(xproto.MotionNotifyEvent)
					return ok && int(m.RootX) == x && int(m.RootY) == y
				})
			}
			done := make(chan error, 1)
			var worker sync.WaitGroup
			worker.Add(1)
			go func() { defer worker.Done(); done <- robotgo.MoveClickE(dx, dy, dispatch.button) }()
			defer worker.Wait()
			waitMotion(dx, dy)       // Admission succeeded while the mapping was still valid.
			setMap(dispatch.changed) // This independent client must run during the Go pause.
			defer setMap(original.Map)
			if err := <-done; !errors.Is(err, robotgo.ErrNotSupported) {
				t.Fatalf("mapping changed after movement: %v", err)
			}
			h.assertNoInputEvent("no press or release under a changed mapping", 30*time.Millisecond)
		})
	}
	for _, remap := range []bool{false, true} {
		name := "drag_refuses_observably_released_hold"
		if remap {
			name = "drag_preserves_reacquired_remapped_hold"
		}
		run(name, func(t *testing.T) {
			if err := robotgo.MoveE(x, y); err != nil {
				t.Fatal(err)
			}
			h.drainEvents()
			defer h.drainEvents()
			done := make(chan error, 1)
			var worker sync.WaitGroup
			worker.Add(1)
			go func() {
				defer worker.Done()
				done <- robotgo.DragSmoothE(x+80, y+20, 2.0, 2.0, 0)
			}()
			defer worker.Wait()
			assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 1}})
			func() {
				if err := xproto.GrabServerChecked(h.conn).Check(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := xproto.UngrabServerChecked(h.conn).Check(); err != nil {
						t.Error(err)
					}
				}()
				if h.inputState().pointerMask&xproto.ButtonMask1 == 0 {
					t.Fatal("strict drag ended before fixture could change its hold")
				}
				h.fakeButton(1, false)
				if remap {
					setMap(swapped)
					h.fakeButton(1, true) // Physical 1 now belongs to the fixture as logical 3.
				}
			}()
			if remap {
				defer setMap(original.Map)
				defer h.fakeButton(1, false)
			}
			err := <-done
			held := h.inputState().pointerMask&xproto.ButtonMask3 != 0
			if !errors.Is(err, robotgo.ErrInputOwnership) || errors.Is(err, robotgo.ErrInputReleasePending) || held != remap {
				t.Fatalf("finished lost strict hold: err=%v foreign right held=%t (want %t)", err, held, remap)
			}
			if err := robotgo.MouseUp("left"); !errors.Is(err, robotgo.ErrInputOwnership) {
				t.Fatalf("retry retained a stale hold: %v", err)
			}
		})
	}
	run("owned_drag_releases_on_original_connection", func(t *testing.T) {
		done := make(chan error, 1)
		var worker sync.WaitGroup
		worker.Add(1)
		go func() {
			defer worker.Done()
			done <- robotgo.DragSmoothE(x11WindowX+180, x11WindowY+50, 2.0, 2.0, 0)
		}()
		defer worker.Wait()
		assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 1}})
		if h.inputState().pointerMask&xproto.ButtonMask1 == 0 {
			t.Fatal("could not observe the live owned hold")
		}
		t.Setenv("DISPLAY", ":65535") // Changed selector is not a new release destination.
		if err := <-done; err != nil {
			t.Fatalf("release of owned drag: %v", err)
		}
		assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{button: 1}})
		if h.inputState().pointerMask&xproto.ButtonMask1 != 0 {
			t.Fatal("original display retained the hold")
		}
	})
	for _, cleanup := range []struct {
		name string
		run  func() error
	}{
		{"mouse_up", func() error { return robotgo.MouseUp("left") }},
		{"close_display", robotgo.CloseMainDisplayE},
		{"set_display", func() error { return robotgo.SetXDisplayName("") }},
	} {
		run("pending_release_"+cleanup.name, func(t *testing.T) {
			h.drainEvents()
			defer h.drainEvents()
			if err := robotgo.RetainCheckedX11PressForIntegrationTest(); !errors.Is(err, robotgo.ErrInputReleasePending) {
				t.Fatalf("failed to retain the fixture's checked press: %v", err)
			}
			if h.inputState().pointerMask&xproto.ButtonMask1 == 0 {
				t.Fatal("expected a real, still-depressed X11 button")
			}
			h.fakeButton(1, false)
			setMap(swapped)
			defer setMap(original.Map)
			h.fakeButton(1, true)
			defer h.fakeButton(1, false)
			err := cleanup.run()
			if !errors.Is(err, robotgo.ErrInputOwnership) || errors.Is(err, robotgo.ErrInputReleasePending) ||
				h.inputState().pointerMask&xproto.ButtonMask3 == 0 {
				t.Fatalf("checked cleanup did not abandon a lost hold: %v", err)
			}
			if err := robotgo.MouseUp("left"); !errors.Is(err, robotgo.ErrInputOwnership) {
				t.Fatalf("stale ownership after cleanup: %v", err)
			}
		})
	}
	run("cached_display_drift_and_explicit_override", func(t *testing.T) {
		display := os.Getenv("DISPLAY")
		t.Setenv("DISPLAY", ":65535")
		for _, action := range actions {
			if err := action.run(); !errors.Is(err, robotgo.ErrNotSupported) {
				t.Fatalf("%s used stale cached display: %v", action.name, err)
			}
		}
		h.assertNoInputEvent("rejected cached display", 30*time.Millisecond)
		if err := robotgo.SetXDisplayName(display); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := robotgo.SetXDisplayName(""); err != nil {
				t.Error(err)
			}
		}()
		for _, action := range actions {
			if err := action.run(); err != nil {
				t.Fatalf("%s explicit display: %v", action.name, err)
			}
			assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: 1}, {button: 1}})
		}
	})
}
