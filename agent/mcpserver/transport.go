package mcpserver

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

const (
	// MinBearerTokenBytes is the minimum length required for local Streamable
	// HTTP bearer authentication tokens.
	MinBearerTokenBytes = 16

	defaultHTTPMaxRequestBodyBytes int64 = 1 << 20
	defaultHTTPSessionTimeout            = 15 * time.Minute
	defaultFrameStreamFPS                = 5
	maxFrameStreamFPS                    = 15
	defaultFrameStreamQuality            = 70
	defaultFrameStreamDiff               = 0.002
)

// StreamableHTTPConfig configures the opt-in local loopback Streamable HTTP
// handler. Authentication is strictly fail-closed: BearerToken must be at
// least MinBearerTokenBytes long, Origin headers are rejected, and Host must
// be loopback.
type StreamableHTTPConfig struct {
	BearerToken       []byte
	EnableFrameStream bool
	HTTPOptions       *mcp.StreamableHTTPOptions
}

// ServeListener accepts local stream connections (such as a mode-0600 Unix
// domain socket) sequentially while keeping the underlying process-exclusive
// agent session warm across client reconnects. Closing ctx stops accepting new
// connections and closes the agent session.
func (s *Server) ServeListener(ctx context.Context, ln net.Listener) (runErr error) {
	if s == nil || s.protocol == nil || s.adapter == nil {
		return fmt.Errorf("mcpserver: uninitialized server")
	}
	if !s.runStarted.CompareAndSwap(false, true) {
		return fmt.Errorf("mcpserver: server already run")
	}
	defer func() {
		runErr = errors.Join(runErr, s.Close())
	}()
	if ctx == nil {
		return fmt.Errorf("mcpserver: nil context")
	}
	if ln == nil {
		return fmt.Errorf("mcpserver: nil listener")
	}

	stopClose := context.AfterFunc(ctx, func() {
		_ = ln.Close()
	})
	defer stopClose()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return ctx.Err()
			}
			return err
		}
		connCtx, connCancel := context.WithCancel(ctx)
		transport := &mcp.IOTransport{Reader: conn, Writer: conn}
		_ = s.protocol.Run(connCtx, transport)
		connCancel()
		_ = conn.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// StreamableHTTPHandler builds an authenticated, loopback-guarded HTTP handler
// exposing MCP Streamable HTTP on /mcp (and /) plus /healthz. When
// cfg.EnableFrameStream is explicitly enabled (and the server allows image
// content), it also exposes authenticated damage-throttled JPEG frame
// endpoints on /v1/frame and /v1/frames (SSE).
//
// Callers must invoke the returned cleanup function on shutdown to zero the
// copied bearer token bytes.
func (s *Server) StreamableHTTPHandler(cfg StreamableHTTPConfig) (http.Handler, func(), error) {
	if s == nil || s.protocol == nil || s.adapter == nil {
		return nil, nil, fmt.Errorf("mcpserver: uninitialized server")
	}
	if len(cfg.BearerToken) < MinBearerTokenBytes {
		return nil, nil, fmt.Errorf("mcpserver: bearer token must be at least %d bytes", MinBearerTokenBytes)
	}
	if cfg.EnableFrameStream && !s.allowImageContent {
		return nil, nil, fmt.Errorf("mcpserver: frame stream requires AllowImageContent")
	}
	if cfg.EnableFrameStream {
		if _, ok := s.adapter.session.(ImageViewSession); !ok {
			return nil, nil, fmt.Errorf("mcpserver: frame stream requires an ImageViewSession")
		}
	}

	token := append([]byte(nil), cfg.BearerToken...)
	cleanup := func() {
		clear(token)
	}

	opts := &mcp.StreamableHTTPOptions{
		MaxRequestBodyBytes: defaultHTTPMaxRequestBodyBytes,
		SessionTimeout:      defaultHTTPSessionTimeout,
	}
	if cfg.HTTPOptions != nil {
		copied := *cfg.HTTPOptions
		if copied.MaxRequestBodyBytes == 0 {
			copied.MaxRequestBodyBytes = defaultHTTPMaxRequestBodyBytes
		}
		if copied.SessionTimeout == 0 {
			copied.SessionTimeout = defaultHTTPSessionTimeout
		}
		copied.DisableLocalhostProtection = false
		opts = &copied
	}

	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		if _, toolErr := s.adapter.begin(); toolErr != nil {
			return nil
		}
		return s.protocol
	}, opts)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/", mcpHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, toolErr := s.adapter.begin(); toolErr != nil {
			http.Error(w, "session closed", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	})
	if cfg.EnableFrameStream {
		mux.HandleFunc("/v1/frame", s.handleSingleFrameHTTP)
		mux.HandleFunc("/v1/frames", s.handleFrameStreamSSE)
	}

	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		// Reject all browser cross-origin requests unconditionally.
		if r.Header.Get("Origin") != "" {
			http.Error(w, "origin header forbidden", http.StatusForbidden)
			return
		}
		if !isLoopbackHostHeader(r.Host) {
			http.Error(w, "non-loopback host forbidden", http.StatusForbidden)
			return
		}
		if !validBearerAuthorization(r.Header.Get("Authorization"), token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="robotgo-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})

	return guarded, cleanup, nil
}

func isLoopbackHostHeader(hostHeader string) bool {
	if hostHeader == "" {
		return false
	}
	host := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
	} else if strings.HasPrefix(hostHeader, "[") && strings.HasSuffix(hostHeader, "]") {
		host = hostHeader[1 : len(hostHeader)-1]
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validBearerAuthorization(header string, expected []byte) bool {
	if len(expected) == 0 {
		return false
	}
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	presented := []byte(header[len(prefix):])
	defer clear(presented)
	return subtle.ConstantTimeCompare(presented, expected) == 1
}

type frameQueryParams struct {
	displayID     int
	quality       int
	maxWidth      int
	maxHeight     int
	diffThreshold float64
	ifChanged     string
	fps           int
}

func parseFrameQueryParams(r *http.Request) (frameQueryParams, error) {
	q := r.URL.Query()
	params := frameQueryParams{
		displayID:     0,
		quality:       defaultFrameStreamQuality,
		diffThreshold: defaultFrameStreamDiff,
		ifChanged:     q.Get("if_changed_since"),
		fps:           defaultFrameStreamFPS,
	}
	if raw := q.Get("display_id"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return params, errors.New("invalid display_id")
		}
		params.displayID = v
	}
	if raw := q.Get("quality"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			return params, errors.New("invalid quality")
		}
		params.quality = v
	}
	if raw := q.Get("max_width"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return params, errors.New("invalid max_width")
		}
		params.maxWidth = v
	}
	if raw := q.Get("max_height"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return params, errors.New("invalid max_height")
		}
		params.maxHeight = v
	}
	if raw := q.Get("diff_threshold"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return params, errors.New("invalid diff_threshold")
		}
		params.diffThreshold = v
	}
	if raw := q.Get("fps"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > maxFrameStreamFPS {
			return params, fmt.Errorf("fps must be between 1 and %d", maxFrameStreamFPS)
		}
		params.fps = v
	}
	return params, nil
}

func (s *Server) handleSingleFrameHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		http.Error(w, toolErr.Message, http.StatusServiceUnavailable)
		return
	}
	viewSession, ok := session.(ImageViewSession)
	if !ok {
		http.Error(w, "image views unavailable", http.StatusNotImplemented)
		return
	}
	params, err := parseFrameQueryParams(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	displayID := params.displayID
	retain := params.ifChanged != ""
	req := agent.ViewRequest{
		FullDisplayID:     &displayID,
		Format:            agent.ViewFormatJPEG,
		Quality:           params.quality,
		MaxWidth:          params.maxWidth,
		MaxHeight:         params.maxHeight,
		IfChangedSince:    params.ifChanged,
		RetainObservation: &retain,
	}
	if params.ifChanged != "" {
		req.DiffThreshold = params.diffThreshold
	}
	view, err := viewSession.View(r.Context(), req)
	if err != nil {
		if view != nil {
			_ = view.Close()
		}
		toolErr := safeToolError(err)
		status := http.StatusInternalServerError
		switch toolErr.Code {
		case agent.ErrorInvalidInput:
			status = http.StatusBadRequest
		case agent.ErrorPolicyDenied:
			status = http.StatusForbidden
		case agent.ErrorSessionClosed:
			status = http.StatusServiceUnavailable
		case agent.ErrorTimedOut:
			status = http.StatusGatewayTimeout
		}
		http.Error(w, toolErr.Message, status)
		return
	}
	defer func() { _ = view.Close() }()
	if view.Metadata.Unchanged {
		w.Header().Set("X-RobotGo-Observation-ID", view.Metadata.ObservationID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	data, err := view.TakeBytes()
	if err != nil {
		http.Error(w, "failed to extract frame bytes", http.StatusInternalServerError)
		return
	}
	defer clear(data)
	w.Header().Set("Content-Type", view.Metadata.MIMEType)
	w.Header().Set("X-RobotGo-Observation-ID", view.Metadata.ObservationID)
	w.Header().Set("X-RobotGo-Width", strconv.Itoa(view.Metadata.Width))
	w.Header().Set("X-RobotGo-Height", strconv.Itoa(view.Metadata.Height))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

type sseFramePayload struct {
	ObservationID string `json:"observation_id"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	MIMEType      string `json:"mime_type"`
	DataBase64    string `json:"data_base64"`
}

func (s *Server) handleFrameStreamSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		http.Error(w, toolErr.Message, http.StatusServiceUnavailable)
		return
	}
	viewSession, ok := session.(ImageViewSession)
	if !ok {
		http.Error(w, "image views unavailable", http.StatusNotImplemented)
		return
	}
	params, err := parseFrameQueryParams(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	interval := time.Second / time.Duration(params.fps)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	lastObsID := ""
	defer func() {
		if lastObsID != "" {
			_ = viewSession.ReleaseObservation(lastObsID)
		}
	}()

	emitOnce := func() bool {
		displayID := params.displayID
		retain := true
		req := agent.ViewRequest{
			FullDisplayID:     &displayID,
			Format:            agent.ViewFormatJPEG,
			Quality:           params.quality,
			MaxWidth:          params.maxWidth,
			MaxHeight:         params.maxHeight,
			IfChangedSince:    lastObsID,
			RetainObservation: &retain,
		}
		if lastObsID != "" {
			req.DiffThreshold = params.diffThreshold
		}
		view, err := viewSession.View(ctx, req)
		if err != nil {
			if view != nil {
				_ = view.Close()
			}
			var actionErr *agent.ActionError
			if errors.As(err, &actionErr) && actionErr.Code == agent.ErrorPolicyDenied {
				// Rate-limit or quota hit: stop stream gracefully.
				return false
			}
			return ctx.Err() == nil && !errors.Is(err, agent.ErrSessionClosed)
		}
		defer func() { _ = view.Close() }()
		if view.Metadata.Unchanged {
			return true
		}
		data, err := view.TakeBytes()
		if err != nil {
			_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
			return false
		}
		encoded := make([]byte, base64.StdEncoding.EncodedLen(len(data)))
		base64.StdEncoding.Encode(encoded, data)
		clear(data)

		payload := sseFramePayload{
			ObservationID: view.Metadata.ObservationID,
			Width:         view.Metadata.Width,
			Height:        view.Metadata.Height,
			MIMEType:      view.Metadata.MIMEType,
			DataBase64:    string(encoded),
		}
		clear(encoded)
		rawJSON, err := json.Marshal(payload)
		if err != nil {
			_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
			return false
		}
		defer clear(rawJSON)

		if lastObsID != "" && lastObsID != view.Metadata.ObservationID {
			_ = viewSession.ReleaseObservation(lastObsID)
		}
		lastObsID = view.Metadata.ObservationID

		if _, err := fmt.Fprintf(w, "event: frame\ndata: %s\n\n", rawJSON); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !emitOnce() {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !emitOnce() {
				return
			}
		}
	}
}
