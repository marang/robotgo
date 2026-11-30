//go:build cgo && linux && wayland && test

package screen

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"go.izoone.com/robotgo"
)

const affinityPeer = "ROBOTGO_TEST_POINTER_AFFINITY_PEER"

func TestNativeWaylandCheckedPointerAffinity(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	const socket = "wl"
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", first)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("WAYLAND_SOCKET", "")
	if err := os.Unsetenv("WAYLAND_SOCKET"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	t.Cleanup(func() {
		if err := robotgo.CloseWaylandInputE(); err != nil {
			t.Error(err)
		}
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, first, socket)
	// Acquire through a legacy entrypoint. A later checked call must not
	// mistake a legacy-created, retained virtual pointer for the new target.
	if err := robotgo.MouseDown("left"); err != nil {
		t.Fatal(err)
	}

	// The protocol mock has process-local state. A separate process gives
	// the second compositor independent wire counters and socket ownership.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeWaylandAffinityPeer$")
	cmd.Env = append(os.Environ(), affinityPeer+"=1", "XDG_RUNTIME_DIR="+second)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	control, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = control.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("peer: %v: %s", err, &log)
		}
	}()
	waitForMockServer(t, second, socket)
	refuse := func(reason string) {
		t.Helper()
		if err := robotgo.MoveSmoothRelativeE(13, -7, 0.0, 0.0, 0); !errors.Is(err, robotgo.ErrNotSupported) {
			t.Fatalf("%s: wrong target was not refused: %v", reason, err)
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", second)
	refuse("different runtime root")
	t.Setenv("XDG_RUNTIME_DIR", first)
	secondPath := filepath.Join(second, socket)
	t.Setenv("WAYLAND_DISPLAY", secondPath)
	refuse("different display")
	t.Setenv("WAYLAND_DISPLAY", socket)
	if err := os.Rename(secondPath, filepath.Join(first, socket)); err != nil {
		t.Fatal(err)
	}
	refuse("same socket name replaced")

	// Release belongs to the old handle even though its pathname now
	// resolves to a different compositor. Wait for the wire observation
	// before closing the transport (a flush is not a compositor roundtrip).
	if err := robotgo.MouseUp("left"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		order, _, _, _, _ := mockDragState()
		if order == 13 && mockPointerFrameCount() == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("original down/up=%d frames=%d", order, mockPointerFrameCount())
		}
		time.Sleep(time.Millisecond)
	}
	if x, y := mockPointerMotion(); x != 0 || y != 0 {
		t.Fatalf("old compositor received motion: %d,%d", x, y)
	}
	// Only after explicit cleanup may the retained device be replaced.
	if err := robotgo.CloseWaylandInputE(); err != nil {
		t.Fatal(err)
	}
	if err := robotgo.MoveSmoothRelativeE(1, 0, 0.0, 0.0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := control.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeWaylandAffinityPeer(t *testing.T) {
	if os.Getenv(affinityPeer) != "1" {
		t.Skip("private protocol fixture")
	}
	socket := os.Getenv("WAYLAND_DISPLAY")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	defer func() { stopMockServer(); cleanupMockServer(t, done) }()
	var signal [1]byte
	if _, err := io.ReadFull(os.Stdin, signal[:]); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		x, y := mockPointerMotion()
		order, _, _, _, _ := mockDragState()
		if x == 256 && y == 0 && mockPointerFrameCount() == 1 && order == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("replacement received dx=%d dy=%d frames=%d buttons=%d", x, y, mockPointerFrameCount(), order)
		}
		time.Sleep(time.Millisecond)
	}
}
