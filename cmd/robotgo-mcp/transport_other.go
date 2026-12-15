//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"go.izoone.com/robotgo/agent/mcpserver"
)

func verifyPrivateFileMode(_ os.FileInfo) error {
	return nil
}

func serveUnixSocket(_ context.Context, _ io.Writer, server *mcpserver.Server, _ string) error {
	_ = server.Close()
	return fmt.Errorf("-transport=unix is not supported on Windows")
}
