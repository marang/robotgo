//go:build windows && !cgo && windowsintegration

package robotgo

import (
	"os"
	"strconv"
	"testing"

	"github.com/tailscale/win"
)

// Exercise button events only on the known fixture's empty client area of a
// disposable runner. The two-point path has no intermediate points to verify.
func exerciseWindowsCheckedDrag(t *testing.T, hwnd win.HWND) {
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_REPOSITORY") != "marang/robotgo" ||
		os.Getenv("GITHUB_SHA") == "" || os.Getenv("GITHUB_REF") != "refs/heads/ci/entire/"+os.Getenv("GITHUB_SHA") {
		t.Skip("checked drag requires the disposable immutable CI ref")
	}
	windowAt := windowsIntegrationUser32.NewProc("WindowFromPoint")
	at := func(p win.POINT) win.HWND {
		// POINT is passed by value: one eight-byte argument on Win64.
		var h uintptr
		if strconv.IntSize == 64 {
			h, _, _ = windowAt.Call(uintptr(uint64(uint32(p.X)) | uint64(uint32(p.Y))<<32))
		} else {
			h, _, _ = windowAt.Call(uintptr(uint32(p.X)), uintptr(uint32(p.Y)))
		}
		return win.HWND(h)
	}
	idle := func() bool {
		keys := windowsIntegrationUser32.NewProc("GetAsyncKeyState")
		for _, key := range []uintptr{win.VK_LBUTTON, win.VK_RBUTTON, win.VK_MBUTTON, win.VK_XBUTTON1, win.VK_XBUTTON2} {
			state, _, _ := keys.Call(key)
			if state&0x8000 != 0 {
				return false
			}
		}
		return true
	}
	a := win.POINT{X: 80, Y: 90}
	if !win.ClientToScreen(hwnd, &a) {
		t.Fatal("cannot resolve fixture client point")
	}
	b := a
	b.X++
	checkOwner := func(t *testing.T) {
		t.Helper()
		if win.GetForegroundWindow() != hwnd || at(a) != hwnd || at(b) != hwnd || !idle() {
			t.Fatal("drag path is not exclusively idle fixture client area")
		}
	}
	checkOwner(t)
	x, y, err := LocationE()
	if err != nil {
		t.Fatal(err)
	}
	attempted := false
	t.Cleanup(func() {
		if attempted && t.Failed() {
			// Retry only this fixture process's owned input; leave its HWND
			// backend available to the surrounding window integration test.
			if err := pureGoWindowsInput.Close(); err != nil {
				t.Errorf("release fixture inputs: %v", err)
				return
			}
		}
		if !idle() {
			t.Error("cannot restore cursor while a button is pressed")
			return
		}
		if err := MoveE(x, y); err != nil {
			t.Error(err)
		}
	})
	if err := MoveE(int(a.X), int(a.Y)); err != nil {
		t.Fatal(err)
	}
	for _, motion := range []struct {
		from, to win.POINT
		run      func() error
	}{
		{a, b, func() error { return MoveSmoothE(int(b.X), int(b.Y), 0.0, 0.0, 0) }},
		{b, a, func() error { return MoveSmoothRelativeE(-1, 0, 0.0, 0.0, 0) }},
	} {
		checkOwner(t)
		sx, sy, err := LocationE()
		if err != nil || sx != int(motion.from.X) || sy != int(motion.from.Y) {
			t.Fatal("smooth fixture no longer owns the starting cursor position")
		}
		if err := motion.run(); err != nil {
			t.Fatal(err)
		}
		x, y, err := LocationE()
		if err != nil || x != int(motion.to.X) || y != int(motion.to.Y) {
			t.Fatal("checked smooth motion did not reach the owned fixture endpoint")
		}
	}
	if !t.Run("checked-move-click", func(t *testing.T) {
		exerciseWindowsOwnedMoveClick(t, hwnd, a, b, checkOwner, &attempted)
	}) {
		return
	}
	for i, p := range []win.POINT{b, a} {
		checkOwner(t)
		wantStart := a
		if i == 1 {
			wantStart = b
		}
		if x, y, err := LocationE(); err != nil || x != int(wantStart.X) || y != int(wantStart.Y) {
			t.Fatal("cursor not on verified fixture point")
		}
		prior := sendWindowsIntegrationMessage(t, hwnd, windowsIntegrationQueryDragMessage)
		attempted = true
		if i == 0 {
			err = DragE(int(p.X), int(p.Y))
		} else {
			err = DragSmoothE(int(p.X), int(p.Y), 0.0, 0.0, 0)
		}
		if err != nil {
			t.Fatal(err)
		}
		waitForWindowsCondition(t, "owned client down and up", func() bool {
			return sendWindowsIntegrationMessage(t, hwnd, windowsIntegrationQueryDragMessage) == prior+0x10001
		})
		if x, y, err := LocationE(); err != nil || x != int(p.X) || y != int(p.Y) {
			t.Fatal("drag did not reach verified client point")
		}
	}
}
