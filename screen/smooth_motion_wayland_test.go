//go:build cgo && linux && wayland && test

package screen

import (
	"errors"
	"testing"
	"time"

	"go.izoone.com/robotgo"
)

func TestNativeWaylandCheckedSmoothMotion(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-smooth"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandInput()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)
	if err := robotgo.MoveSmoothE(20, 10, 0.0, 0.0, 0); !errors.Is(err, robotgo.ErrNotSupported) {
		t.Fatalf("absolute smooth move without observation: %v", err)
	}
	// A large delta must not turn into a per-pixel, million-frame transaction.
	if err := robotgo.MoveSmoothRelativeE(-1_000_000, 17, 0.0, 0.0, 0); err != nil {
		t.Fatal(err)
	}
	const fixed = 256
	deadline := time.Now().Add(time.Second)
	for {
		dx, dy := mockPointerMotion()
		if dx == -1_000_000*fixed && dy == 17*fixed && mockPointerFrameCount() > 1 {
			if frames := mockPointerFrameCount(); frames > 240 {
				t.Fatalf("unbounded relative protocol frames: %d", frames)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("relative protocol delta=(%d,%d), frames=%d", dx, dy, mockPointerFrameCount())
		}
		time.Sleep(time.Millisecond)
	}
}
