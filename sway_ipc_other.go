//go:build !unix

package robotgo

import (
	"errors"
	"time"
)

var errSwayIPCUnavailable = errors.New("sway IPC socket unavailable")

func hasSwayIPC() bool {
	return false
}

func querySwayTreeIPC(_ time.Duration) ([]byte, error) {
	return nil, errSwayIPCUnavailable
}

func resetSwayIPCClient() {}
