//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"go.izoone.com/robotgo/agent/mcpserver"
)

func verifyPrivateFileMode(info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("file must not be accessible by group or others (expected mode 0600)")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		if stat.Uid != uint32(os.Geteuid()) {
			return fmt.Errorf("file must be owned by current user")
		}
	}
	return nil
}

// openPrivateSecretFile opens a secret file without following symlinks and
// validates its regular-file type, ownership, and mode 0600 on the open FD
// (preventing Lstat->Open TOCTOU races).
func openPrivateSecretFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("secret file must be a regular file")
	}
	if err := verifyPrivateFileMode(info); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func verifyPrivateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink directory %q", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("not a directory: %q", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("directory %q must not be accessible by group or others (expected mode 0700)", dir)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		if stat.Uid != uint32(os.Geteuid()) {
			return fmt.Errorf("directory %q must be owned by current user", dir)
		}
	}
	return nil
}

func serveUnixSocket(
	ctx context.Context,
	stderr io.Writer,
	server *mcpserver.Server,
	socketPath string,
) (returnErr error) {
	startedServing := false
	defer func() {
		if !startedServing {
			returnErr = errors.Join(returnErr, server.Close())
		}
	}()

	parent := filepath.Dir(socketPath)
	if _, err := os.Lstat(parent); os.IsNotExist(err) {
		if mkErr := os.MkdirAll(parent, 0o700); mkErr != nil {
			return fmt.Errorf("create unix socket directory: %w", mkErr)
		}
	}
	if err := verifyPrivateDir(parent); err != nil {
		return fmt.Errorf("unix socket parent directory: %w", err)
	}
	if existing, err := os.Lstat(socketPath); err == nil {
		if existing.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("refusing to overwrite non-socket path %q", socketPath)
		}
		// Probe whether another live daemon already owns this socket before unlinking.
		if probeConn, dialErr := net.DialTimeout("unix", socketPath, 200*time.Millisecond); dialErr == nil {
			_ = probeConn.Close()
			return fmt.Errorf("refusing to clobber active unix socket %q", socketPath)
		}
		if rmErr := os.Remove(socketPath); rmErr != nil {
			return fmt.Errorf("remove stale unix socket: %w", rmErr)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect unix socket path: %w", err)
	}

	// Restrict umask around bind so the socket is created mode 0600 atomically
	// inside the verified mode-0700 parent directory.
	prevMask := syscall.Umask(0o177)
	ln, err := net.Listen("unix", socketPath)
	syscall.Umask(prevMask)
	if err != nil {
		return fmt.Errorf("listen unix socket %q: %w", socketPath, err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(socketPath)
	}()
	if err := os.Chmod(socketPath, 0o600); err != nil {
		return fmt.Errorf("chmod 0600 unix socket: %w", err)
	}

	_, _ = fmt.Fprintf(stderr, "robotgo-mcp: serving MCP over private unix socket %s (mode 0600)\n", socketPath)
	startedServing = true
	return server.ServeListener(ctx, ln)
}
