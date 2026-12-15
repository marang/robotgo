//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"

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
) error {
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
		if rmErr := os.Remove(socketPath); rmErr != nil {
			return fmt.Errorf("remove stale unix socket: %w", rmErr)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect unix socket path: %w", err)
	}

	ln, err := net.Listen("unix", socketPath)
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
	return server.ServeListener(ctx, ln)
}
