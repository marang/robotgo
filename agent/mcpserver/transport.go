package mcpserver

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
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
	maxConsecutiveSSEBackendErrors       = 3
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

type rollingFrameTracker struct {
	mu           sync.Mutex
	byDisplayID  map[int]string
	viewSession  ImageViewSession
	trackerClose bool
}

func (t *rollingFrameTracker) replace(displayID int, newObsID string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.trackerClose {
		t.mu.Unlock()
		if newObsID != "" {
			_ = t.viewSession.ReleaseObservation(newObsID)
		}
		return
	}
	prev := t.byDisplayID[displayID]
	t.byDisplayID[displayID] = newObsID
	t.mu.Unlock()
	if prev != "" && prev != newObsID {
		_ = t.viewSession.ReleaseObservation(prev)
	}
}

func (t *rollingFrameTracker) closeAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.trackerClose = true
	ids := make([]string, 0, len(t.byDisplayID))
	for _, id := range t.byDisplayID {
		if id != "" {
			ids = append(ids, id)
		}
	}
	clear(t.byDisplayID)
	t.mu.Unlock()
	for _, id := range ids {
		_ = t.viewSession.ReleaseObservation(id)
	}
}

// StreamableHTTPHandler builds an authenticated, loopback-guarded HTTP handler
// exposing MCP Streamable HTTP on /mcp (and /) plus /healthz. When
// cfg.EnableFrameStream is explicitly enabled (and the server allows image
// content), it also exposes authenticated damage-throttled JPEG frame
// endpoints on /v1/frame and /v1/frames (SSE).
//
// Callers must invoke the returned cleanup function on shutdown to zero the
// copied bearer token bytes and release any rolling frame baselines.
func (s *Server) StreamableHTTPHandler(cfg StreamableHTTPConfig) (http.Handler, func(), error) {
	if s == nil || s.protocol == nil || s.adapter == nil {
		return nil, nil, fmt.Errorf("mcpserver: uninitialized server")
	}
	if len(cfg.BearerToken) < MinBearerTokenBytes {
		return nil, nil, fmt.Errorf("mcpserver: bearer token must be at least %d bytes", MinBearerTokenBytes)
	}
	var frameTracker *rollingFrameTracker
	if cfg.EnableFrameStream {
		if !s.allowImageContent {
			return nil, nil, fmt.Errorf("mcpserver: frame stream requires AllowImageContent")
		}
		vs, ok := s.adapter.session.(ImageViewSession)
		if !ok {
			return nil, nil, fmt.Errorf("mcpserver: frame stream requires an ImageViewSession")
		}
		frameTracker = &rollingFrameTracker{
			byDisplayID: make(map[int]string),
			viewSession: vs,
		}
	}

	var (
		authMu     sync.RWMutex
		authClosed bool
		token      = append([]byte(nil), cfg.BearerToken...)
	)
	cleanup := func() {
		authMu.Lock()
		authClosed = true
		clear(token)
		token = nil
		authMu.Unlock()
		frameTracker.closeAll()
	}

	opts := &mcp.StreamableHTTPOptions{
		MaxRequestBodyBytes: defaultHTTPMaxRequestBodyBytes,
		SessionTimeout:      defaultHTTPSessionTimeout,
	}
	if cfg.HTTPOptions != nil {
		copied := *cfg.HTTPOptions
		if copied.MaxRequestBodyBytes <= 0 {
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
	mux.Handle("/{$}", mcpHandler)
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
		mux.HandleFunc("/v1/frame", func(w http.ResponseWriter, r *http.Request) {
			s.handleSingleFrameHTTP(w, r, frameTracker)
		})
		mux.HandleFunc("/v1/frames", s.handleFrameStreamSSE)
	}

	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		// Reject all browser Origin headers unconditionally (including empty Origin).
		if len(r.Header["Origin"]) > 0 {
			http.Error(w, "origin header forbidden", http.StatusForbidden)
			return
		}
		if !isLoopbackHostHeader(r.Host) {
			http.Error(w, "non-loopback host forbidden", http.StatusForbidden)
			return
		}
		authMu.RLock()
		if authClosed || len(token) == 0 {
			authMu.RUnlock()
			http.Error(w, "server closed", http.StatusServiceUnavailable)
			return
		}
		authed := validBearerAuthorization(r.Header.Get("Authorization"), token)
		authMu.RUnlock()
		if !authed {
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

func httpStatusForToolError(toolErr *ToolError) int {
	if toolErr == nil {
		return http.StatusInternalServerError
	}
	switch toolErr.Code {
	case agent.ErrorInvalidInput:
		return http.StatusBadRequest
	case agent.ErrorPolicyDenied:
		return http.StatusForbidden
	case agent.ErrorUnsupported:
		return http.StatusNotImplemented
	case agent.ErrorSessionClosed:
		return http.StatusServiceUnavailable
	case agent.ErrorTimedOut:
		return http.StatusGatewayTimeout
	default:
		return http.StatusInternalServerError
	}
}

func (s *Server) handleSingleFrameHTTP(w http.ResponseWriter, r *http.Request, tracker *rollingFrameTracker) {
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
	// Retain a single rolling baseline per display so subsequent
	// if_changed_since polls hit and previous baselines are immediately zeroed.
	retain := true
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
			if !view.Metadata.Unchanged && view.Metadata.ObservationID != "" {
				_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
			}
			_ = view.Close()
		}
		te := safeToolError(err)
		http.Error(w, te.Message, httpStatusForToolError(te))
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
		_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
		http.Error(w, "failed to extract frame bytes", http.StatusInternalServerError)
		return
	}
	defer clear(data)
	tracker.replace(displayID, view.Metadata.ObservationID)
	w.Header().Set("Content-Type", view.Metadata.MIMEType)
	w.Header().Set("X-RobotGo-Observation-ID", view.Metadata.ObservationID)
	w.Header().Set("X-RobotGo-Width", strconv.Itoa(view.Metadata.Width))
	w.Header().Set("X-RobotGo-Height", strconv.Itoa(view.Metadata.Height))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writeSSEFrameEvent(w http.ResponseWriter, meta agent.ViewMetadata, jpegBytes []byte) error {
	// Format the SSE JSON event directly into a mutable byte buffer so the
	// base64 desktop image never becomes an unzeroable immutable Go string.
	b64Len := base64.StdEncoding.EncodedLen(len(jpegBytes))
	var buf bytes.Buffer
	buf.Grow(b64Len + 192)
	defer func() {
		clear(buf.Bytes())
		buf.Reset()
	}()
	buf.WriteString("event: frame\ndata: {\"observation_id\":")
	buf.WriteString(strconv.Quote(meta.ObservationID))
	buf.WriteString(",\"width\":")
	buf.WriteString(strconv.Itoa(meta.Width))
	buf.WriteString(",\"height\":")
	buf.WriteString(strconv.Itoa(meta.Height))
	buf.WriteString(",\"mime_type\":")
	buf.WriteString(strconv.Quote(meta.MIMEType))
	buf.WriteString(",\"data_base64\":\"")
	b64 := make([]byte, b64Len)
	defer clear(b64)
	base64.StdEncoding.Encode(b64, jpegBytes)
	buf.Write(b64)
	buf.WriteString("\"}\n\n")
	_, err := w.Write(buf.Bytes())
	return err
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

	ctx := r.Context()
	interval := time.Second / time.Duration(params.fps)
	lastObsID := ""
	defer func() {
		if lastObsID != "" {
			_ = viewSession.ReleaseObservation(lastObsID)
		}
	}()

	headersSent := false
	consecutiveErrors := 0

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
				if !view.Metadata.Unchanged && view.Metadata.ObservationID != "" {
					_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
				}
				_ = view.Close()
			}
			te := safeToolError(err)
			if !headersSent {
				http.Error(w, te.Message, httpStatusForToolError(te))
				return false
			}
			switch te.Code {
			case agent.ErrorPolicyDenied, agent.ErrorInvalidInput, agent.ErrorUnsupported, agent.ErrorSessionClosed:
				return false
			}
			consecutiveErrors++
			return ctx.Err() == nil && consecutiveErrors < maxConsecutiveSSEBackendErrors
		}
		defer func() { _ = view.Close() }()
		consecutiveErrors = 0

		if !headersSent {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			headersSent = true
		}
		if view.Metadata.Unchanged {
			flusher.Flush()
			return true
		}
		data, err := view.TakeBytes()
		if err != nil {
			_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
			return false
		}
		writeErr := writeSSEFrameEvent(w, view.Metadata, data)
		clear(data)
		if writeErr != nil {
			_ = viewSession.ReleaseObservation(view.Metadata.ObservationID)
			return false
		}
		if lastObsID != "" && lastObsID != view.Metadata.ObservationID {
			_ = viewSession.ReleaseObservation(lastObsID)
		}
		lastObsID = view.Metadata.ObservationID
		flusher.Flush()
		return true
	}

	if !emitOnce() {
		return
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if !emitOnce() {
				return
			}
			timer.Reset(interval)
		}
	}
}
