//go:build cgo && linux && wayland && test

package screen

import (
	"errors"
	"testing"
	"time"

	"go.izoone.com/robotgo"
)

func TestNativeWaylandCheckedClickOnRealOutput(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-output-gap"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointerGap, done)
	t.Cleanup(func() {
		if err := robotgo.CloseWaylandInputE(); err != nil {
			t.Error(err)
		}
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)
	// Selected outputs are [0,64) and [96,160). Their bounding rectangle
	// includes x=80, but the compositor cannot point to an output there.
	if err := robotgo.MoveClickE(80, 16, "left"); err == nil {
		t.Fatal("clicked in the gap between outputs")
	}
	if err := robotgo.DragE(80, 16, "right"); err == nil {
		t.Fatal("pressed for a drag into the gap")
	}
	if frames := mockPointerFrameCount(); frames != 0 {
		t.Fatalf("rejected target submitted %d pointer frames", frames)
	}
	if err := robotgo.MoveClickE(100, 16, "left"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		seq, down, up, x, y := mockDragState()
		frames := mockPointerFrameCount()
		// Move; then absolute target plus press in one frame; then release.
		if seq == 2213 && down == 0x110 && up == down && x == 100*65535/160 && y == 16*65535/64 && frames == 3 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("sequence=%d buttons=%d/%d mapped=%d,%d frames=%d", seq, down, up, x, y, frames)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNativeWaylandCheckedDragOwnsVirtualPointer(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-drag"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	t.Cleanup(func() {
		if err := robotgo.CloseWaylandInputE(); err != nil {
			t.Error(err)
		}
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)
	if err := robotgo.DragSmoothE(8, 16); !errors.Is(err, robotgo.ErrNotSupported) {
		t.Fatalf("smooth drag without observable origin: %v", err)
	}
	if err := robotgo.DragE(64, 16, "right"); err == nil {
		t.Fatal("accepted out-of-bounds drag")
	}
	if err := robotgo.DragE(8, 16, "right"); err != nil {
		t.Fatal(err)
	}
	// The synthetic output is 64x64. No setup/validation path may have
	// produced button requests before this successful drag.
	deadline := time.Now().Add(time.Second)
	for {
		sequence, down, up, x, y := mockDragState()
		const linuxBtnRight = 0x111
		if sequence == 123 && down == linuxBtnRight && up == linuxBtnRight && x == 8*65535/64 && y == 16*65535/64 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("wrong protocol sequence=%d down=%d up=%d mapped=(%d,%d)", sequence, down, up, x, y)
		}
		time.Sleep(time.Millisecond)
	}
	if err := robotgo.MouseDown("right"); err != nil {
		t.Fatal(err)
	}
	if err := robotgo.DragE(4, 5, "right"); !errors.Is(err, robotgo.ErrInputOwnership) {
		t.Fatalf("stole existing hold: %v", err)
	}
	if err := robotgo.MouseUp("right"); err != nil {
		t.Fatalf("original hold lost: %v", err)
	}
}
