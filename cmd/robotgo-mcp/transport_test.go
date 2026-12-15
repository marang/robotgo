package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.izoone.com/robotgo/agent"
	"go.izoone.com/robotgo/agent/mcpserver"
)

func TestTransportFlagValidationFailClosed(t *testing.T) {
	policy := defaultPolicy()

	// Reject non-loopback HTTP bind.
	if err := validateLoopbackListenAddr("0.0.0.0:8080"); err == nil {
		t.Fatal("expected 0.0.0.0 to be rejected")
	}
	if err := validateLoopbackListenAddr("192.168.1.10:8080"); err == nil {
		t.Fatal("expected LAN IP to be rejected")
	}
	if err := validateLoopbackListenAddr("127.0.0.1:0"); err != nil {
		t.Fatalf("expected 127.0.0.1:0 to be accepted, got %v", err)
	}
	if err := validateLoopbackListenAddr("[::1]:0"); err != nil {
		t.Fatalf("expected [::1]:0 to be accepted, got %v", err)
	}

	// Reject frame stream without -allow-image-content.
	err := validateTransportOptions(transportOptions{
		mode:              transportHTTP,
		httpListen:        "127.0.0.1:0",
		httpTokenEnv:      "TOK",
		enableFrameStream: true,
	}, policy, false)
	if err == nil {
		t.Fatal("expected -enable-frame-stream without -allow-image-content to fail")
	}

	// Reject multiple token sources.
	_, err = loadHTTPBearerToken(transportOptions{
		mode:          transportHTTP,
		httpTokenEnv:  "A",
		httpTokenFile: "/tmp/b",
		httpTokenFD:   -1,
	})
	if err == nil {
		t.Fatal("expected multiple token sources to fail")
	}

	// Reject short token from env.
	t.Setenv("ROBOTGO_TEST_SHORT_TOKEN", "short")
	if _, err := loadHTTPBearerToken(transportOptions{
		mode:         transportHTTP,
		httpTokenEnv: "ROBOTGO_TEST_SHORT_TOKEN",
		httpTokenFD:  -1,
	}); err == nil {
		t.Fatal("expected short token to fail")
	}

	// Accept valid mode-0600 token file and reject world-readable token file on Unix.
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("super-secret-bishop-token-123456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok, err := loadHTTPBearerToken(transportOptions{
		mode:          transportHTTP,
		httpTokenFile: tokenFile,
		httpTokenFD:   -1,
	})
	if err != nil {
		t.Fatalf("valid token file failed: %v", err)
	}
	if string(tok) != "super-secret-bishop-token-123456" {
		t.Fatalf("unexpected token value")
	}
	clear(tok)

	if runtime.GOOS != "windows" {
		if err := os.Chmod(tokenFile, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadHTTPBearerToken(transportOptions{
			mode:          transportHTTP,
			httpTokenFile: tokenFile,
			httpTokenFD:   -1,
		}); err == nil {
			t.Fatal("expected 0644 token file to fail closed")
		}
	}
}

func TestRunStreamableHTTPAndUnixSmoke(t *testing.T) {
	t.Setenv("ROBOTGO_TEST_HTTP_TOK", "bishop-http-test-token-9876543210")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	var stderr bytes.Buffer
	err := run(ctx, []string{
		"-transport", "http",
		"-http-listen", "127.0.0.1:0",
		"-http-token-env", "ROBOTGO_TEST_HTTP_TOK",
	}, &stderr, nil, func(cfg agent.Config) (mcpserver.Session, error) {
		return &fakeMainSession{}, nil
	})
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("run HTTP failed: %v (stderr=%s)", err, stderr.String())
	}

	if runtime.GOOS != "windows" {
		base := "/tmp"
		if info, err := os.Stat(base); err != nil || !info.IsDir() {
			base = ""
		}
		dir, err := os.MkdirTemp(base, "rg-*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		sock := filepath.Join(dir, "m.sock")
		uCtx, uCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer uCancel()
		stderr.Reset()
		err = run(uCtx, []string{
			"-transport", "unix",
			"-unix-socket", sock,
		}, &stderr, nil, func(cfg agent.Config) (mcpserver.Session, error) {
			return &fakeMainSession{}, nil
		})
		if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			t.Fatalf("run unix failed: %v (stderr=%s)", err, stderr.String())
		}
	}
}

type fakeMainSession struct{}

func (*fakeMainSession) Catalog() agent.OperationCatalog { return agent.OperationCatalog{} }
func (*fakeMainSession) Observe(context.Context, agent.ObserveRequest) (*agent.Observation, error) {
	return &agent.Observation{}, nil
}
func (*fakeMainSession) DryRun(context.Context, agent.ActionRequest) (agent.ActionResult, error) {
	return agent.ActionResult{}, nil
}
func (*fakeMainSession) Execute(context.Context, agent.ActionRequest) (agent.ActionResult, error) {
	return agent.ActionResult{}, nil
}
func (*fakeMainSession) Close() error { return nil }
