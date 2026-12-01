//go:build cgo && wayland && test

package robotgo

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaylandUnavailableSmoothCompositesDoNotConnect(t *testing.T) {
	dir := t.TempDir()
	const socket = "wl-test"
	t.Setenv(checkedPointerRuntimeDir, dir)
	t.Setenv(checkedPointerWaylandSocket, "")
	if err := os.Unsetenv(checkedPointerWaylandSocket); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envWaylandDisplay, socket)
	t.Setenv(envDisplay, "")
	for _, action := range []struct {
		name string
		run  func() error
	}{
		{"DragSmoothE", func() error { return DragSmoothE(2, 4, 0.0, 0.0, 0) }},
		{"MovesClickE", func() error { return MovesClickE(2, 4, "left") }},
	} {
		t.Run(action.name, func(t *testing.T) {
			listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, socket), Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			if err := listener.SetDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			connected := make(chan error, 1)
			go func() {
				conn, err := listener.AcceptUnix()
				if err == nil {
					// A regression must return rather than block while it
					// waits for a compositor reply from the synthetic peer.
					_ = conn.Close()
				}
				connected <- err
			}()
			if err := action.run(); !errors.Is(err, ErrNotSupported) {
				t.Errorf("%s: %v, want ErrNotSupported", action.name, err)
			}
			var netErr net.Error
			if err := <-connected; !errors.As(err, &netErr) || !netErr.Timeout() {
				t.Fatalf("unsupported smooth composite connected to the private socket: %v", err)
			}
		})
	}
}
