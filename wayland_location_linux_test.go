package robotgo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type cursorFixture struct{ dir, display, signature, socket string }

func newCursorFixture(t *testing.T) cursorFixture {
	t.Helper()
	// Do not include the Go test name in sun_path: it can exceed the Linux
	// Unix-socket pathname limit in otherwise valid build environments.
	dir, err := os.MkdirTemp("", "rg-hc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	f := cursorFixture{dir: dir, display: "wayland-fixture", signature: "instance_123"}
	instance := filepath.Join(dir, hyprRuntimeSubdir, f.signature)
	if err := os.MkdirAll(instance, 0700); err != nil {
		t.Fatal(err)
	}
	f.socket = filepath.Join(instance, hyprCommandSocket)
	t.Setenv(envDisplay, ":invalid-robotgo-display")
	t.Setenv(envWaylandDisplay, f.display)
	t.Setenv(envHyprlandSignature, f.signature)
	t.Setenv(cursorRuntimeEnv, dir)
	unsetInheritedCursorSocket(t)
	t.Setenv(cursorSessionTypeEnv, "wayland")
	return f
}

func unsetInheritedCursorSocket(t *testing.T) {
	t.Helper()
	t.Setenv(cursorInheritedSocketEnv, "") // Register restoration first.
	if err := os.Unsetenv(cursorInheritedSocketEnv); err != nil {
		t.Fatal(err)
	}
}

// Never inject into a named fixture until its read-only query has matched
// the credentials of the actual Wayland and Hyprland IPC peers.
func moveVerifiedHyprlandFixturePointer(x, y int, move func(int, int) error) error {
	if _, _, err := waylandPointerLocation(); err != nil {
		return err
	}
	return move(x, y)
}

func closeCursorFixture(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Errorf("close fixture resource: %v", err)
	}
}

func serveCursorFixture(t *testing.T, path string, serve func(net.Conn)) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			serve(c)
			closeCursorFixture(t, c)
		}
	}()
	t.Cleanup(func() { closeCursorFixture(t, l); <-done })
}

func (f cursorFixture) serveDisplay(t *testing.T) {
	serveCursorFixture(t, filepath.Join(f.dir, f.display), func(c net.Conn) {
		buf := make([]byte, 1)
		if n, err := c.Read(buf); n != 0 || err != io.EOF {
			t.Error("display identity connection received data or did not close")
		}
	})
}

func TestHyprlandLocation(t *testing.T) {
	f := newCursorFixture(t)
	f.serveDisplay(t)
	replies := make(chan string, 1)
	serveCursorFixture(t, f.socket, func(c net.Conn) {
		b := make([]byte, len(hyprCursorRequest))
		if _, err := io.ReadFull(c, b); err != nil || string(b) != "j/cursorpos" {
			t.Error("unexpected cursor request")
			return
		}
		select {
		case reply := <-replies:
			_, _ = io.WriteString(c, reply)
		case <-time.After(time.Second):
			t.Error("missing fixture response")
		}
	})
	for _, tc := range []struct{ x, y int }{{-321, 42}, {0, 0}, {17, -1}} {
		replies <- fmt.Sprintf("{\"y\":%d,\"x\":%d}\n", tc.y, tc.x)
		x, y, err := LocationE()
		if x != tc.x || y != tc.y || err != nil {
			t.Fatalf("got (%d,%d,%v), want (%d,%d,nil)", x, y, err, tc.x, tc.y)
		}
		// Exercise both supported spellings of the same Wayland endpoint.
		t.Setenv(envWaylandDisplay, filepath.Join(f.dir, f.display))
	}
	replies <- `{"error":"unavailable"}`
	if _, _, err := LocationE(); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("bad reply: %v", err)
	}
}

func TestHyprlandCursorReply(t *testing.T) {
	for _, invalid := range []string{"", "null", "{}", "[]", `{"x":0}`, `{"x":null,"y":0}`,
		`{"X":0,"y":0}`, `{"x":0,"x":0,"y":0}`, `{"x":0,"y":2.5}`, `{"x":"2","y":0}`,
		`{"x":2147483648,"y":0}`, `{"x":0,"y":-2147483649}`, `{"x":0,"y":0}{}`, `{"x":0,"y":0,`,
		`{"x":0,"y":0,"error":"denied"}`} {
		if _, _, err := decodeHyprCursor([]byte(invalid)); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func fixedCursorFixture(t *testing.T, x, y int) cursorFixture {
	t.Helper()
	f := newCursorFixture(t)
	f.serveDisplay(t)
	serveCursorFixture(t, f.socket, func(c net.Conn) {
		request := make([]byte, len(hyprCursorRequest))
		if _, err := io.ReadFull(c, request); err != nil || string(request) != hyprCursorRequest {
			t.Error("unexpected compositor request")
			return
		}
		_, _ = fmt.Fprintf(c, `{"x":%d,"y":%d}`, x, y)
	})
	return f
}

func TestHyprlandLocationColorDoesNotCapture(t *testing.T) {
	f := fixedCursorFixture(t, -310, 47)
	bus := filepath.Join(f.dir, "bus")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+bus)
	serveCursorFixture(t, bus, func(net.Conn) { t.Error("pointer color contacted the portal bus") })
	if x, y, err := LocationE(); err != nil || x != -310 || y != 47 {
		t.Fatalf("logical pointer = (%d,%d), %v", x, y, err)
	}
	t.Setenv(envForcePortal, "")
	for _, backend := range []string{"", "wl_shm", "dmabuf", waylandBackendPortalName, waylandBackendScreenCast} {
		t.Setenv(envWaylandBackend, backend)
		for _, display := range [][]int{nil, {1}} {
			if color, err := GetLocationColor(display...); color != "" || !errors.Is(err, ErrNotSupported) {
				t.Errorf("backend %q display %v: got (%q, %v), want empty color and ErrNotSupported", backend, display, color, err)
			}
		}
	}
}

func TestHyprlandLocationRejectsUntrustedEndpoints(t *testing.T) {
	f := newCursorFixture(t)
	f.serveDisplay(t)
	serveCursorFixture(t, f.socket, func(net.Conn) { t.Error("queried unexpected IPC endpoint") })
	for _, tc := range []struct{ env, value string }{
		{envHyprlandSignature, ""}, {envHyprlandSignature, "../instance_123"}, {envHyprlandSignature, "."},
		{envWaylandDisplay, "../wayland-fixture"}, {envWaylandDisplay, ""}, {envWaylandDisplay, "/elsewhere/wayland-fixture"},
		{envWaylandDisplay, "@abstract"}, {envHyprlandSignature, "absent"}, {cursorRuntimeEnv, "relative"},
		{cursorRuntimeEnv, "/"}, {cursorInheritedSocketEnv, "3"}, {cursorInheritedSocketEnv, ""},
	} {
		t.Run(tc.env+"_"+filepath.Base(tc.value), func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			if _, _, err := LocationE(); !errors.Is(err, ErrNotSupported) {
				t.Fatalf("unexpected result %v", err)
			}
		})
	}
	t.Run("symlink-state", func(t *testing.T) {
		if err := os.Symlink(f.signature, filepath.Join(f.dir, hyprRuntimeSubdir, "alias")); err != nil {
			t.Fatal(err)
		}
		t.Setenv(envHyprlandSignature, "alias")
		if _, _, err := LocationE(); !errors.Is(err, ErrNotSupported) {
			t.Fatal(err)
		}
	})
	if err := os.Chmod(f.dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LocationE(); !errors.Is(err, ErrNotSupported) {
		t.Fatal(err)
	}
	uid := uint32(os.Geteuid())
	if hyprTrustedPeer(&unix.Ucred{Pid: 1, Uid: uid ^ 1}, uid) || hyprTrustedPeer(&unix.Ucred{Uid: uid}, uid) ||
		hyprOwnedPath(f.dir, uid^1, unix.S_IFDIR, 0) {
		t.Fatal("accepted an untrusted owner or peer")
	}
}

func TestHyprlandLocationLimits(t *testing.T) {
	f := newCursorFixture(t)
	f.serveDisplay(t)
	stop := make(chan struct{})
	responses := make(chan bool, 2)
	serveCursorFixture(t, f.socket, func(c net.Conn) {
		b := make([]byte, len(hyprCursorRequest))
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		if <-responses {
			<-stop
			return
		}
		_, _ = io.WriteString(c, `{"x":0,"y":0}`+strings.Repeat(" ", hyprMaxCursorReply))
	})
	t.Cleanup(func() { close(stop) })
	responses <- false
	if _, _, err := LocationE(); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("oversized reply: %v", err)
	}
	responses <- true
	start := time.Now()
	if _, _, err := hyprPointerLocation(f.dir, f.display, f.signature, time.Now().Add(60*time.Millisecond)); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("unbounded or successful stalled query: %v", err)
	}
}

// The independent fake server owns a different process credential, even
// though its socket is in our private runtime and belongs to the same user.
func TestHyprlandLocationWrongSession(t *testing.T) {
	const marker = "ROBOTGO_HYPRLAND_FIXTURE_CHILD"
	if os.Getenv(marker) == "1" {
		// Pipes and the socket directory are supplied only by the parent test.
		path := os.Args[len(os.Args)-1]
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer closeCursorFixture(t, l)
		ready := os.NewFile(3, "ready")
		_, err = ready.Write([]byte{1})
		closeCursorFixture(t, ready)
		if err != nil {
			t.Fatal(err)
		}
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer closeCursorFixture(t, c)
		var b [1]byte
		if n, err := c.Read(b[:]); n != 0 || err != io.EOF {
			t.Fatal("unverified peer received request bytes")
		}
		return
	}
	f := newCursorFixture(t)
	f.serveDisplay(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer closeCursorFixture(t, r)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHyprlandLocationWrongSession$", "--", f.socket)
	cmd.Env = append(os.Environ(), marker+"=1")
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	closeCursorFixture(t, w) // Only the child should keep the write end.
	if err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			var exitErr *exec.ExitError
			if err := cmd.Wait(); err != nil && !errors.As(err, &exitErr) && !errors.Is(err, ctx.Err()) {
				t.Errorf("reap canceled fixture: %v", err)
			}
		}
	}()
	var ready [1]byte
	if _, err := io.ReadFull(r, ready[:]); err != nil {
		t.Fatal(err)
	}
	if err := moveVerifiedHyprlandFixturePointer(320, 180, func(int, int) error {
		t.Error("attempted to move a pointer on an unverified compositor")
		return nil
	}); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("wrong session: %v", err)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatalf("untrusted peer received data or failed: %v", err)
	}
}
