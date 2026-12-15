//go:build unix

package robotgo

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

type mockSwayIPCServer struct {
	sockPath      string
	listener      net.Listener
	mu            sync.Mutex
	payload       []byte
	badMagic      bool
	badRespType   bool
	dropAfterNext bool
	accepts       atomic.Int32
	requests      atomic.Int32
	done          chan struct{}
}

func startMockSwayIPCServer(t testing.TB, payload string) *mockSwayIPCServer {
	t.Helper()
	base := "/tmp"
	if info, err := os.Stat(base); err != nil || !info.IsDir() {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "rg-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("chmod socket dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sockPath := filepath.Join(dir, "s.sock")
	listener, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	srv := &mockSwayIPCServer{
		sockPath: sockPath,
		listener: listener,
		payload:  []byte(payload),
		done:     make(chan struct{}),
	}
	go srv.serve()
	t.Cleanup(func() {
		resetSwayIPCClient()
		_ = listener.Close()
		<-srv.done
	})
	return srv
}

func (s *mockSwayIPCServer) setPayload(payload string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payload = []byte(payload)
}

func (s *mockSwayIPCServer) setDropAfterNext(drop bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropAfterNext = drop
}

func (s *mockSwayIPCServer) setBadMagic(bad bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.badMagic = bad
}

func (s *mockSwayIPCServer) serve() {
	defer close(s.done)
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.accepts.Add(1)
		go s.handleConn(conn)
	}
}

func (s *mockSwayIPCServer) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	for {
		var hdr [swayIPCHeaderSize]byte
		if _, err := io.ReadFull(conn, hdr[:]); err != nil {
			return
		}
		if string(hdr[:6]) != swayIPCMagic {
			return
		}
		reqLen := binary.LittleEndian.Uint32(hdr[6:10])
		if reqLen > 0 {
			discard := make([]byte, reqLen)
			if _, err := io.ReadFull(conn, discard); err != nil {
				return
			}
		}
		reqType := binary.LittleEndian.Uint32(hdr[10:14])
		s.requests.Add(1)

		s.mu.Lock()
		payload := append([]byte(nil), s.payload...)
		badMagic := s.badMagic
		badType := s.badRespType
		drop := s.dropAfterNext
		if drop {
			s.dropAfterNext = false
		}
		s.mu.Unlock()

		var resp [swayIPCHeaderSize]byte
		if badMagic {
			copy(resp[:6], "nope!!")
		} else {
			copy(resp[:6], swayIPCMagic)
		}
		binary.LittleEndian.PutUint32(resp[6:10], uint32(len(payload)))
		if badType {
			binary.LittleEndian.PutUint32(resp[10:14], reqType+1)
		} else {
			binary.LittleEndian.PutUint32(resp[10:14], reqType)
		}
		if err := writeFull(conn, resp[:]); err != nil {
			return
		}
		if err := writeFull(conn, payload); err != nil {
			return
		}
		if drop {
			return
		}
	}
}

func TestSwayIPCPersistentConnectionAndReconnectWithoutSwaymsg(t *testing.T) {
	const treeA = `{"type":"root","nodes":[{"type":"workspace","nodes":[{"type":"con","focused":true,"pid":4242,"name":"Scene - Blender","app_id":"blender"}]}]}`
	const treeB = `{"type":"root","nodes":[{"type":"workspace","nodes":[{"type":"con","focused":true,"pid":5151,"name":"model.FCStd - FreeCAD","app_id":"org.freecad.FreeCAD"}]}]}`

	srv := startMockSwayIPCServer(t, treeA)
	// Empty PATH proves native i3-ipc works without swaymsg installed.
	t.Setenv(testEnvPath, t.TempDir())
	t.Setenv(envWaylandDisplay, "wayland-1")
	t.Setenv(envDisplay, "")
	t.Setenv(envSwaySock, srv.sockPath)
	t.Setenv(envDesktop, "sway")
	resetSwayIPCClient()

	if !hasSwayIPC() {
		t.Fatal("hasSwayIPC() = false, want true for live unix socket")
	}

	// Query identity, title, and PID over the same persistent socket.
	identity, err := getSwayActiveWindowIdentity()
	if err != nil || identity.AppID != "blender" || identity.Title != "Scene - Blender" {
		t.Fatalf("getSwayActiveWindowIdentity() = %+v, %v", identity, err)
	}
	title, err := getSwayActiveWindowTitle()
	if err != nil || title != "Scene - Blender" {
		t.Fatalf("getSwayActiveWindowTitle() = %q, %v", title, err)
	}
	pid, err := getSwayActiveWindowPID()
	if err != nil || pid != 4242 {
		t.Fatalf("getSwayActiveWindowPID() = %d, %v", pid, err)
	}
	if got := srv.accepts.Load(); got != 1 {
		t.Fatalf("socket accepts = %d, want 1 (persistent connection reuse)", got)
	}
	if got := srv.requests.Load(); got != 3 {
		t.Fatalf("socket requests = %d, want 3", got)
	}

	// Force server to close connection after next reply, then verify transparent reconnect.
	srv.setDropAfterNext(true)
	if _, err := getSwayActiveWindowIdentity(); err != nil {
		t.Fatalf("pre-drop query failed: %v", err)
	}
	srv.setPayload(treeB)
	identity, err = getSwayActiveWindowIdentity()
	if err != nil || identity.AppID != "org.freecad.FreeCAD" || identity.Title != "model.FCStd - FreeCAD" {
		t.Fatalf("post-reconnect getSwayActiveWindowIdentity() = %+v, %v", identity, err)
	}
	if got := srv.accepts.Load(); got != 2 {
		t.Fatalf("socket accepts after reconnect = %d, want 2", got)
	}

	// Switching SWAYSOCK closes the old connection and connects to the new socket.
	srv2 := startMockSwayIPCServer(t, treeA)
	t.Setenv(envSwaySock, srv2.sockPath)
	identity, err = getSwayActiveWindowIdentity()
	if err != nil || identity.AppID != "blender" {
		t.Fatalf("switched socket identity = %+v, %v", identity, err)
	}
	if got := srv2.accepts.Load(); got != 1 {
		t.Fatalf("second server accepts = %d, want 1", got)
	}

	// Malformed response magic fails closed without swaymsg.
	srv2.setBadMagic(true)
	if _, err := getSwayActiveWindowIdentity(); !errors.Is(err, errWindowIdentityUnavailable) {
		t.Fatalf("bad magic error = %v, want errWindowIdentityUnavailable", err)
	}
}

func BenchmarkSwayIPCActiveWindowIdentity(b *testing.B) {
	const tree = `{"type":"root","nodes":[{"type":"workspace","nodes":[{"type":"con","focused":true,"pid":4242,"name":"Boosteroid","app_id":"io.github.marang.boosteroid"}]}]}`
	srv := startMockSwayIPCServer(b, tree)
	b.Setenv(testEnvPath, b.TempDir())
	b.Setenv(envSwaySock, srv.sockPath)
	resetSwayIPCClient()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		id, err := getSwayActiveWindowIdentity()
		if err != nil || id.AppID != "io.github.marang.boosteroid" {
			b.Fatalf("getSwayActiveWindowIdentity() = %+v, %v", id, err)
		}
	}
}
