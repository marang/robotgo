package robotgo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cursorRuntimeEnv         = "XDG_RUNTIME_DIR"
	cursorInheritedSocketEnv = "WAYLAND_SOCKET"
	cursorSessionTypeEnv     = "XDG_SESSION_TYPE"
	hyprRuntimeSubdir        = "hypr"
	hyprCommandSocket        = ".socket.sock"
	hyprCursorRequest        = "j/cursorpos"
	hyprCursorTimeout        = 750 * time.Millisecond
	hyprMaxCursorReply       = 256
)

// An inherited FD or a session with no verifiable Wayland endpoint must not
// accidentally turn this observation into an Xwayland or portal operation.
func waylandLocationSelected() bool {
	_, inherited := os.LookupEnv(cursorInheritedSocketEnv)
	return inherited || os.Getenv(envWaylandDisplay) != "" ||
		strings.EqualFold(strings.TrimSpace(os.Getenv(cursorSessionTypeEnv)), string(DisplayServerWayland))
}

func waylandPointerLocation() (int, int, error) {
	// libwayland treats presence as an FD override, even when the value is
	// malformed. In that case the named socket is not the active endpoint.
	if _, inherited := os.LookupEnv(cursorInheritedSocketEnv); inherited {
		return 0, 0, fmt.Errorf("%w: inherited Wayland endpoint cannot be verified", ErrNotSupported)
	}
	x, y, err := hyprPointerLocation(os.Getenv(cursorRuntimeEnv), os.Getenv(envWaylandDisplay),
		os.Getenv(envHyprlandSignature), time.Now().Add(hyprCursorTimeout))
	if err != nil {
		return 0, 0, fmt.Errorf("%w: Hyprland pointer observation: %w", ErrNotSupported, err)
	}
	return x, y, nil
}

func hyprPathComponent(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, ch := range name {
		if ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-' || ch == '.' {
			continue
		}
		return false
	}
	return true
}

func hyprPointerLocation(runtimeDir, display, signature string, deadline time.Time) (int, int, error) {
	if !hyprPathComponent(signature) || !filepath.IsAbs(runtimeDir) || runtimeDir == "/" || filepath.Clean(runtimeDir) != runtimeDir {
		return 0, 0, errors.New("no trusted Hyprland runtime")
	}
	if filepath.IsAbs(display) && filepath.Dir(display) == runtimeDir && filepath.Clean(display) == display {
		display = filepath.Base(display)
	}
	if !hyprPathComponent(display) {
		return 0, 0, errors.New("invalid display socket name")
	}
	uid := uint32(os.Geteuid())
	resolved, err := filepath.EvalSymlinks(runtimeDir)
	if err != nil || resolved != runtimeDir || !hyprOwnedPath(runtimeDir, uid, unix.S_IFDIR, 0077) {
		return 0, 0, errors.New("untrusted runtime directory")
	}
	root := filepath.Join(runtimeDir, hyprRuntimeSubdir)
	instance := filepath.Join(root, signature)
	if !hyprOwnedPath(root, uid, unix.S_IFDIR, 0022) || !hyprOwnedPath(instance, uid, unix.S_IFDIR, 0022) {
		return 0, 0, errors.New("untrusted instance directory")
	}
	dial := net.Dialer{Deadline: deadline}
	connect := func(path string) (*net.UnixConn, *unix.Ucred, error) {
		if !hyprOwnedPath(path, uid, unix.S_IFSOCK, 0) {
			return nil, nil, errors.New("untrusted socket")
		}
		conn, err := dial.Dial("unix", path)
		if err != nil {
			return nil, nil, errors.New("socket unavailable")
		}
		c := conn.(*net.UnixConn)
		cred, err := hyprPeer(c)
		if err != nil || !hyprTrustedPeer(cred, uid) {
			closeHyprSocket(c)
			return nil, nil, errors.New("unverified socket peer")
		}
		return c, cred, nil
	}
	// Keep both connections open. A same-user IPC socket from a *different*
	// compositor is not authoritative for this Wayland display.
	wl, compositor, err := connect(filepath.Join(runtimeDir, display))
	if err != nil {
		return 0, 0, err
	}
	defer closeHyprSocket(wl)
	ipc, peer, err := connect(filepath.Join(instance, hyprCommandSocket))
	if err != nil {
		return 0, 0, err
	}
	defer closeHyprSocket(ipc)
	if peer.Pid != compositor.Pid {
		return 0, 0, errors.New("different compositor peers")
	}
	if err := ipc.SetDeadline(deadline); err != nil {
		return 0, 0, errors.New("cannot bound request")
	}
	if _, err := io.WriteString(ipc, hyprCursorRequest); err != nil {
		return 0, 0, errors.New("request failed")
	}
	// Hyprland closes this one-shot connection after the complete reply.
	data, err := io.ReadAll(io.LimitReader(ipc, hyprMaxCursorReply+1))
	if err != nil || len(data) > hyprMaxCursorReply {
		return 0, 0, errors.New("incomplete or oversized reply")
	}
	return decodeHyprCursor(data)
}

func closeHyprSocket(c *net.UnixConn) {
	// No pending writes are committed by Close: the identity connection sends
	// nothing, and the one-shot request must receive its complete reply or fail.
	_ = c.Close()
}

func hyprOwnedPath(path string, uid, kind, forbidden uint32) bool {
	var st unix.Stat_t
	return unix.Lstat(path, &st) == nil && st.Uid == uid && st.Mode&unix.S_IFMT == kind && st.Mode&forbidden == 0
}

func hyprTrustedPeer(cred *unix.Ucred, uid uint32) bool {
	return cred != nil && cred.Pid > 0 && cred.Uid == uid
}

func hyprPeer(c *net.UnixConn) (*unix.Ucred, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, err
	}
	var cred *unix.Ucred
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		cred, sockErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return nil, err
	}
	return cred, sockErr
}

func decodeHyprCursor(data []byte) (int, int, error) {
	invalid := errors.New("invalid cursor coordinates")
	d := json.NewDecoder(bytes.NewReader(data))
	open, err := d.Token()
	if err != nil || open != json.Delim('{') {
		return 0, 0, invalid
	}
	var x, y *int32 // Hyprland reports two signed C integers in logical layout units.
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return 0, 0, invalid
		}
		var dest **int32
		switch key {
		case "x":
			dest = &x
		case "y":
			dest = &y
		default:
			return 0, 0, invalid
		}
		if *dest != nil || d.Decode(dest) != nil || *dest == nil {
			return 0, 0, invalid
		}
	}
	if _, err := d.Token(); err != nil || x == nil || y == nil {
		return 0, 0, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, 0, invalid
	}
	return int(*x), int(*y), nil
}
