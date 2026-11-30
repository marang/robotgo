//go:build cgo && linux && wayland && test

package screen

import (
	"errors"
	"os"
	"testing"
	"time"

	"go.izoone.com/robotgo"
)

func TestNativeWaylandCheckedScrollWire(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-checked-scroll"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("WAYLAND_SOCKET", "")
	// Even an empty WAYLAND_SOCKET selects the inherited-fd path in libwayland.
	if err := os.Unsetenv("WAYLAND_SOCKET"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISPLAY", "")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandInput()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)
	if err := robotgo.ScrollRelativeE(1001, 1, 0); err == nil {
		t.Fatal("accepted an excessive axis")
	}
	if err := robotgo.ScrollRelativeE(2, -3, 0); err != nil {
		t.Fatal(err)
	}
	const wantFrames = 5
	deadline := time.Now().Add(time.Second)
	for mockPointerFrameCount() < wantFrames && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := mockPointerFrameCount(); got != wantFrames {
		t.Fatalf("wheel frames = %d, want %d", got, wantFrames)
	}
	for axis, want := range []int32{1, -1} { // down, left
		count, source, _, value, detent := mockPointerScroll(uint32(axis))
		if count != wantFrames || source != 0 || value != 15*256*want || detent != want {
			t.Errorf("axis %d: source %d (%d), value %d, detent %d", axis, source, count, value, detent)
		}
	}
	// Reopen a new virtual pointer on the very same socket while the original
	// smooth scroll is between pulses. Socket-name equality is insufficient.
	result := make(chan error, 1)
	go func() { result <- robotgo.ScrollSmoothE(1, 2, 250) }()
	deadline = time.Now().Add(time.Second)
	for mockPointerFrameCount() < wantFrames+1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := mockPointerFrameCount(); got != wantFrames+1 {
		t.Fatalf("missing first smooth detent, frames=%d", got)
	}
	if err := robotgo.CloseWaylandInputE(); err != nil {
		t.Fatal(err)
	}
	if err := robotgo.ScrollRelativeE(0, -1, 0); err != nil {
		t.Fatal(err)
	} // receipt on replacement
	select {
	case err := <-result:
		if !errors.Is(err, robotgo.ErrNotSupported) {
			t.Fatalf("reopened pointer reused: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("smooth scroll did not stop")
	}
	if got := mockPointerFrameCount(); got != wantFrames+2 {
		t.Fatalf("extra wheel input after replacement: frames=%d", got)
	}
}
