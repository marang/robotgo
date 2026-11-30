//go:build linux && x11integration && !wayland

package robotgo_test

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"go.izoone.com/robotgo"
)

// Always start a separate Xvfb, even when the caller supplied a DISPLAY.
// The observer deliberately holds and remaps wheel buttons on that server.
func TestNativeX11CheckedScroll(t *testing.T) {
	if !robotgo.GetRuntimeBackendInfo().CGOEnabled {
		t.Skip("native CGO")
	}
	runPrivateX11CheckedScroll(t, true)
}

func TestPureGoX11CheckedScroll(t *testing.T) {
	if robotgo.GetRuntimeBackendInfo().CGOEnabled {
		t.Skip("Pure-Go")
	}
	runPrivateX11CheckedScroll(t, false)
}

func runPrivateX11CheckedScroll(t *testing.T, native bool) {
	t.Helper()
	if os.Getenv(x11RequiredEnv) != "1" {
		t.Skip("requires the disposable Xvfb integration runner")
	}
	const childArg = "robotgo-private-checked-wheel-xvfb"
	if !slices.Equal(flag.Args(), []string{childArg}) {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -nolisten tcp -noreset",
			os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=10s", "-test.v", "--", childArg)
		privateDir := t.TempDir()
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + privateDir, "TMPDIR=" + privateDir,
			"LANG=C", x11RequiredEnv + "=1"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
		cmd.WaitDelay = time.Second
		if output, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(output), "--- PASS: "+t.Name()+" (") {
			t.Fatalf("private Xvfb: %v\n%s", err, output)
		}
		return
	}
	h := newX11InputHarness(t)
	if err := robotgo.MoveE(x11WindowX+10, x11WindowY+10); err != nil {
		t.Fatal(err)
	}
	h.drainEvents()
	for _, tc := range []struct{ delta, button int }{{2, 4}, {-2, 5}} {
		if err := robotgo.ScrollSmoothE(tc.delta, 1, 0); err != nil {
			t.Fatal(err)
		}
		button := xproto.Button(tc.button)
		assertButtonEvents(t, h.waitForButtonEvents(4), []x11ButtonEvent{
			{pressed: true, button: button}, {button: button},
			{pressed: true, button: button}, {button: button},
		})
	}
	if err := robotgo.ScrollSmoothE(1, 1, 0, 1); !errors.Is(err, robotgo.ErrNotSupported) {
		t.Fatalf("horizontal plus vertical = %v", err)
	}
	if err := robotgo.ScrollSmoothE(1001, 1, 0); err == nil {
		t.Fatal("accepted excessive vertical wheel input")
	}
	h.assertNoInputEvent("rejected mixed or excessive scroll", 50*time.Millisecond)

	// Native relative observation and delivery must agree on this Xvfb's origin.
	mx, my := h.queryPointer()
	if !native {
		mx, my = 0, 0
	}
	if err := robotgo.ScrollRelativeE(-mx, 1-my, 0); err != nil {
		t.Fatal(err)
	}
	assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: 4}, {button: 4}})

	result := make(chan error, 1)
	go func() { result <- robotgo.ScrollSmoothE(1, 2, 250) }()
	assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: 4}, {button: 4}})
	if err := robotgo.CloseMainDisplayE(); err != nil {
		t.Fatal(err)
	}
	if err := robotgo.MouseReady(); err != nil {
		t.Fatal(err)
	} // same selector, new live connection
	select {
	case err := <-result:
		if !errors.Is(err, robotgo.ErrNotSupported) {
			t.Fatalf("reopened display: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("smooth scroll did not stop")
	}
	h.assertNoInputEvent("remaining scroll detents on replacement", 50*time.Millisecond)

	mapping, err := xproto.GetPointerMapping(h.conn).Reply()
	if err != nil || mapping == nil || len(mapping.Map) < 5 {
		t.Fatalf("read Xvfb button map: %v", err)
	}
	setMap := func(m []byte) {
		t.Helper()
		reply, err := xproto.SetPointerMapping(h.conn, byte(len(m)), m).Reply()
		if err != nil || reply == nil || reply.Status != xproto.MappingStatusSuccess {
			t.Fatalf("set Xvfb button map: %+v, %v", reply, err)
		}
	}
	swapped := append([]byte(nil), mapping.Map...)
	swapped[3], swapped[4] = swapped[4], swapped[3]
	swapped[0], swapped[2] = swapped[2], swapped[0]
	setMap(swapped)
	t.Cleanup(func() { setMap(mapping.Map) })
	h.fakeButton(4, true)
	assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 5}})
	for _, fresh := range []bool{false, true} {
		if fresh {
			if err := robotgo.CloseMainDisplayE(); err != nil {
				t.Fatal(err)
			}
		}
		if err := robotgo.ScrollSmoothE(1, 1, 0); !errors.Is(err, robotgo.ErrNotSupported) {
			t.Fatalf("non-identity wheel mapping (fresh=%v) = %v", fresh, err)
		}
	}
	h.assertNoInputEvent("scroll with remapped wheel", 50*time.Millisecond)
	if h.inputState().pointerMask&xproto.ButtonMask5 == 0 {
		t.Fatal("released the foreign remapped wheel")
	}
	h.fakeButton(4, false)
	h.waitForButtonEvents(1)
	if !native {
		h.fakeButton(1, true)
		assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: 3}})
		for _, action := range []func() error{
			func() error { return robotgo.MoveClickE(x11WindowX+20, x11WindowY+20) },
			func() error { return robotgo.MovesClickE(x11WindowX+20, x11WindowY+20) },
			func() error { return robotgo.DragE(x11WindowX+20, x11WindowY+20) },
			func() error { return robotgo.DragSmoothE(x11WindowX+20, x11WindowY+20) },
		} {
			if err := action(); !errors.Is(err, robotgo.ErrNotSupported) {
				t.Fatalf("remapped checked pointer: %v", err)
			}
		}
		h.assertNoInputEvent("action on remapped held pointer", 50*time.Millisecond)
		if h.inputState().pointerMask&xproto.ButtonMask3 == 0 {
			t.Fatal("released the foreign remapped pointer")
		}
		h.fakeButton(1, false)
		h.waitForButtonEvents(1)
	}
	setMap(mapping.Map)

	h.fakeButton(4, true)
	t.Cleanup(func() { h.fakeButton(4, false) })
	h.waitForButtonEvents(1)
	if err := robotgo.ScrollSmoothE(1, 1, 0); !errors.Is(err, robotgo.ErrInputOwnership) {
		t.Fatalf("foreign hold = %v", err)
	}
	if state := h.inputState(); state.pointerMask&xproto.ButtonMask4 == 0 {
		t.Fatal("released foreign wheel hold")
	}
	h.assertNoInputEvent("scroll over foreign hold", 50*time.Millisecond)
}
