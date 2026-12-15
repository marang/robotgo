package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"go.izoone.com/robotgo/agent"
	"go.izoone.com/robotgo/agent/mcpserver"
)

const (
	transportStdio = "stdio"
	transportUnix  = "unix"
	transportHTTP  = "http"

	maxTokenBytes = 4096
)

type transportOptions struct {
	mode              string
	unixSocket        string
	httpListen        string
	httpTokenEnv      string
	httpTokenFile     string
	httpTokenFD       int
	enableFrameStream bool
}

func validateLoopbackListenAddr(addr string) error {
	if strings.TrimSpace(addr) == "" {
		return fmt.Errorf("-http-listen is required for -transport=http")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid -http-listen address %q: %w", addr, err)
	}
	if port == "" {
		return fmt.Errorf("-http-listen requires an explicit port (or :0)")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing non-loopback -http-listen host %q (only 127.0.0.1, [::1], or localhost are permitted)", host)
	}
	return nil
}

func loadHTTPBearerToken(opts transportOptions) ([]byte, error) {
	sources := 0
	if opts.httpTokenEnv != "" {
		sources++
	}
	if opts.httpTokenFile != "" {
		sources++
	}
	if opts.httpTokenFD >= 0 {
		sources++
	}
	if sources != 1 {
		return nil, fmt.Errorf("-transport=http requires exactly one bearer token source (-http-token-env, -http-token-file, or -http-token-fd)")
	}

	var raw []byte
	switch {
	case opts.httpTokenEnv != "":
		val, ok := os.LookupEnv(opts.httpTokenEnv)
		if !ok {
			return nil, fmt.Errorf("bearer token environment variable %q is not set", opts.httpTokenEnv)
		}
		raw = []byte(val)
	case opts.httpTokenFile != "":
		if opts.httpTokenFile == policyStdinPath {
			return nil, fmt.Errorf("bearer token file cannot be stdin (-)")
		}
		f, err := openPrivateSecretFile(opts.httpTokenFile)
		if err != nil {
			return nil, fmt.Errorf("open bearer token file: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxTokenBytes+1))
		closeErr := f.Close()
		if readErr != nil {
			clear(data)
			return nil, fmt.Errorf("read bearer token file: %w", readErr)
		}
		if closeErr != nil {
			clear(data)
			return nil, fmt.Errorf("close bearer token file: %w", closeErr)
		}
		if len(data) > maxTokenBytes {
			clear(data)
			return nil, fmt.Errorf("bearer token exceeds %d-byte limit", maxTokenBytes)
		}
		raw = data
	case opts.httpTokenFD >= 0:
		if opts.httpTokenFD <= 2 {
			return nil, fmt.Errorf("refusing stdio file descriptor %d for bearer token", opts.httpTokenFD)
		}
		f := os.NewFile(uintptr(opts.httpTokenFD), "robotgo-http-token-fd")
		if f == nil {
			return nil, fmt.Errorf("invalid bearer token file descriptor %d", opts.httpTokenFD)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxTokenBytes+1))
		_ = f.Close()
		if readErr != nil {
			clear(data)
			return nil, fmt.Errorf("read bearer token fd: %w", readErr)
		}
		if len(data) > maxTokenBytes {
			clear(data)
			return nil, fmt.Errorf("bearer token exceeds %d-byte limit", maxTokenBytes)
		}
		raw = data
	}

	trimmed := bytes.TrimRight(raw, "\r\n")
	token := append([]byte(nil), trimmed...)
	clear(raw)
	if len(token) < mcpserver.MinBearerTokenBytes {
		clear(token)
		return nil, fmt.Errorf("bearer token must be at least %d bytes", mcpserver.MinBearerTokenBytes)
	}
	if bytes.ContainsAny(token, "\r\n") {
		clear(token)
		return nil, fmt.Errorf("bearer token must be a single line")
	}
	return token, nil
}

func validateTransportOptions(opts transportOptions, policy agent.Policy, allowImageContent bool) error {
	switch opts.mode {
	case "", transportStdio:
		if opts.unixSocket != "" || opts.httpListen != "" || opts.httpTokenEnv != "" || opts.httpTokenFile != "" || opts.httpTokenFD >= 0 {
			return fmt.Errorf("transport-specific flags require -transport=unix or -transport=http")
		}
		if opts.enableFrameStream {
			return fmt.Errorf("-enable-frame-stream requires -transport=http")
		}
		return nil
	case transportUnix:
		if opts.unixSocket == "" {
			return fmt.Errorf("-unix-socket is required for -transport=unix")
		}
		if opts.httpListen != "" || opts.httpTokenEnv != "" || opts.httpTokenFile != "" || opts.httpTokenFD >= 0 {
			return fmt.Errorf("HTTP flags cannot be combined with -transport=unix")
		}
		if opts.enableFrameStream {
			return fmt.Errorf("-enable-frame-stream requires -transport=http")
		}
		return nil
	case transportHTTP:
		if opts.unixSocket != "" {
			return fmt.Errorf("-unix-socket cannot be combined with -transport=http")
		}
		if err := validateLoopbackListenAddr(opts.httpListen); err != nil {
			return err
		}
		sources := 0
		if opts.httpTokenEnv != "" {
			sources++
		}
		if opts.httpTokenFile != "" {
			sources++
		}
		if opts.httpTokenFD >= 0 {
			sources++
		}
		if sources != 1 {
			return fmt.Errorf("-transport=http requires exactly one bearer token source (-http-token-env, -http-token-file, or -http-token-fd)")
		}
		if opts.enableFrameStream {
			if !allowImageContent {
				return fmt.Errorf("-enable-frame-stream requires -allow-image-content")
			}
			if !policyAllowsOperation(policy, agent.OperationView) {
				return fmt.Errorf("-enable-frame-stream requires desktop.view in policy")
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported -transport %q (expected stdio, unix, or http)", opts.mode)
	}
}

func serveStreamableHTTP(
	ctx context.Context,
	stderr io.Writer,
	server *mcpserver.Server,
	opts transportOptions,
) (returnErr error) {
	defer func() {
		returnErr = errors.Join(returnErr, server.Close())
	}()

	token, err := loadHTTPBearerToken(opts)
	if err != nil {
		return err
	}
	defer clear(token)

	handler, cleanupToken, err := server.StreamableHTTPHandler(mcpserver.StreamableHTTPConfig{
		BearerToken:       token,
		EnableFrameStream: opts.enableFrameStream,
	})
	if err != nil {
		return err
	}
	defer cleanupToken()

	ln, err := net.Listen("tcp", opts.httpListen)
	if err != nil {
		return fmt.Errorf("listen loopback HTTP %q: %w", opts.httpListen, err)
	}
	defer func() { _ = ln.Close() }()
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); !ok || !tcpAddr.IP.IsLoopback() {
		return fmt.Errorf("refusing non-loopback bound address %q", ln.Addr().String())
	}

	_, _ = fmt.Fprintf(stderr, "robotgo-mcp: serving authenticated loopback Streamable HTTP on http://%s/mcp\n", ln.Addr().String())

	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			_ = httpServer.Close()
		}
		if serveErr := <-errCh; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return errors.Join(ctx.Err(), serveErr)
		}
		return ctx.Err()
	case serveErr := <-errCh:
		if errors.Is(serveErr, http.ErrServerClosed) {
			return nil
		}
		return serveErr
	}
}
