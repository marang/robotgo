//go:build unix

package robotgo

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	swayIPCMagic           = "i3-ipc"
	swayIPCHeaderSize      = 14
	swayIPCMsgGetTree      = uint32(4)
	maxSwayIPCPayloadBytes = 16 << 20
)

var (
	errSwayIPCUnavailable = errors.New("sway IPC socket unavailable")
	swayIPC               = &swayIPCClient{}
)

type swayIPCClient struct {
	mu       sync.Mutex
	sockPath string
	conn     net.Conn
}

func resolveSwayIPCSocketPath() string {
	return strings.TrimSpace(os.Getenv(envSwaySock))
}

func hasSwayIPC() bool {
	path := resolveSwayIPCSocketPath()
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSocket != 0
}

func querySwayTreeIPC(timeout time.Duration) ([]byte, error) {
	return swayIPC.query(resolveSwayIPCSocketPath(), swayIPCMsgGetTree, timeout)
}

func resetSwayIPCClient() {
	swayIPC.close()
}

func (c *swayIPCClient) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *swayIPCClient) closeLocked() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	c.sockPath = ""
}

func (c *swayIPCClient) query(sockPath string, msgType uint32, timeout time.Duration) ([]byte, error) {
	if sockPath == "" {
		return nil, errSwayIPCUnavailable
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("%w: %s", errInvalidWindowCommandBound, timeout)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn != nil && c.sockPath != sockPath {
		c.closeLocked()
	}

	deadline := time.Now().Add(timeout)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, context.DeadlineExceeded
		}
		reused := c.conn != nil
		if !reused {
			conn, err := net.DialTimeout("unix", sockPath, remaining)
			if err != nil {
				return nil, fmt.Errorf("dial sway IPC socket: %w", err)
			}
			c.conn = conn
			c.sockPath = sockPath
		}

		payload, err := swayIPCRoundTrip(c.conn, msgType, deadline)
		if err == nil {
			return payload, nil
		}
		lastErr = err
		c.closeLocked()
		var netErr net.Error
		if !reused || (errors.As(err, &netErr) && netErr.Timeout()) {
			break
		}
	}
	return nil, lastErr
}

func swayIPCRoundTrip(conn net.Conn, msgType uint32, deadline time.Time) ([]byte, error) {
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set sway IPC deadline: %w", err)
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	var req [swayIPCHeaderSize]byte
	copy(req[:6], swayIPCMagic)
	binary.LittleEndian.PutUint32(req[6:10], 0)
	binary.LittleEndian.PutUint32(req[10:14], msgType)

	if err := writeFull(conn, req[:]); err != nil {
		return nil, fmt.Errorf("write sway IPC request: %w", err)
	}

	var respHeader [swayIPCHeaderSize]byte
	if _, err := io.ReadFull(conn, respHeader[:]); err != nil {
		return nil, fmt.Errorf("read sway IPC response header: %w", err)
	}
	if string(respHeader[:6]) != swayIPCMagic {
		return nil, errors.New("invalid sway IPC response magic")
	}
	payloadLen := binary.LittleEndian.Uint32(respHeader[6:10])
	respType := binary.LittleEndian.Uint32(respHeader[10:14])
	if respType != msgType {
		return nil, fmt.Errorf("unexpected sway IPC response type %d, want %d", respType, msgType)
	}
	if payloadLen > maxSwayIPCPayloadBytes {
		return nil, fmt.Errorf("sway IPC payload length %d exceeds limit %d", payloadLen, maxSwayIPCPayloadBytes)
	}

	payload := make([]byte, payloadLen)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, fmt.Errorf("read sway IPC payload: %w", err)
	}
	return payload, nil
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
