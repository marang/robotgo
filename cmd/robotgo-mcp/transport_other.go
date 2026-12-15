//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"go.izoone.com/robotgo/agent/mcpserver"
)

func openPrivateSecretFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("secret file must be a regular non-symlink file")
	}
	return os.Open(path)
}

func serveUnixSocket(_ context.Context, _ io.Writer, server *mcpserver.Server, _ string) error {
	_ = server.Close()
	return fmt.Errorf("-transport=unix is not supported on Windows")
}
