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
	runPrivateX11CheckedScroll(t)
}

func TestPureGoX11CheckedScroll(t *testing.T) {
	if robotgo.GetRuntimeBackendInfo().CGOEnabled {
		t.Skip("Pure-Go")
	}
	runPrivateX11CheckedScroll(t)
}

func runPrivateX11CheckedScroll(t *testing.T) {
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
	for _, tc := range []struct {
		name    string
		mapping []byte
		logical xproto.Button
		mask    uint16
	}{
		{"identity", mapping.Map, 4, xproto.ButtonMask4},
		{"remapped", swapped, 5, xproto.ButtonMask5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setMap(tc.mapping)
			t.Cleanup(func() { setMap(mapping.Map) })
			h.conn.Sync()
			h.drainEvents()
			h.fakeButton(4, true)
			t.Cleanup(func() { h.fakeButton(4, false) })
			assertButtonEvents(t, h.waitForButtonEvents(1), []x11ButtonEvent{{pressed: true, button: tc.logical}})
			for _, action := range []func() error{
				func() error { return robotgo.ScrollSmoothE(1, 2, 0) },
				func() error { return robotgo.ScrollSmoothE(0, 1, 0) },
				func() error { return robotgo.ScrollRelativeE(0, 0) },
				func() error { return robotgo.ScrollRelativeE(0, 1) },
			} {
				if err := action(); !errors.Is(err, robotgo.ErrNotSupported) {
					t.Fatalf("checked scroll on shared X11: %v", err)
				}
			}
			if h.inputState().pointerMask&tc.mask == 0 {
				t.Fatal("released a foreign wheel button")
			}
			h.assertNoInputEvent("checked scroll with a foreign wheel hold", 50*time.Millisecond)
		})
	}
}
