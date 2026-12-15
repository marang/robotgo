package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

type fakeFrameViewSession struct {
	fakeSession
	mu       sync.Mutex
	calls    int
	closed   int
	released []string
}

func (f *fakeFrameViewSession) Close() error {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
	return f.fakeSession.Close()
}

func (f *fakeFrameViewSession) ReleaseObservation(id string) error {
	f.mu.Lock()
	f.released = append(f.released, id)
	f.mu.Unlock()
	return nil
}

func stripJPEGAppSegments(raw []byte) []byte {
	var clean []byte
	clean = append(clean, raw[0], raw[1])
	for off := 2; off < len(raw); {
		if raw[off] != 0xFF {
			break
		}
		marker := raw[off+1]
		if marker == 0xD9 {
			clean = append(clean, 0xFF, 0xD9)
			break
		}
		if marker == 0xDA {
			clean = append(clean, raw[off:]...)
			break
		}
		segLen := int(raw[off+2])<<8 | int(raw[off+3])
		if marker >= 0xE0 && marker <= 0xEF {
			off += 2 + segLen
			continue
		}
		clean = append(clean, raw[off:off+2+segLen]...)
		off += 2 + segLen
	}
	return clean
}

func (f *fakeFrameViewSession) View(_ context.Context, req agent.ViewRequest) (*agent.View, error) {
	f.mu.Lock()
	f.calls++
	callNum := f.calls
	f.mu.Unlock()

	if req.IfChangedSince != "" && callNum >= 2 {
		return &agent.View{
			Metadata: agent.ViewMetadata{
				SchemaVersion:        agent.ViewSchemaVersion,
				ObservationID:        req.IfChangedSince,
				CreatedAt:            time.Now().UTC(),
				Region:               agent.CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 8, Height: 8},
				Width:                8,
				Height:               8,
				Backend:              "fake-ring",
				MIMEType:             agent.ViewMIMETypeJPEG,
				Unchanged:            true,
				MatchedObservationID: req.IfChangedSince,
			},
		}, nil
	}

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(callNum * 20), G: 100, B: 150, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		return nil, err
	}
	clean := stripJPEGAppSegments(buf.Bytes())
	meta := agent.ViewMetadata{
		SchemaVersion: agent.ViewSchemaVersion,
		ObservationID: "observation-42",
		CreatedAt:     time.Now().UTC(),
		Region:        agent.CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 8, Height: 8},
		Width:         8,
		Height:        8,
		Backend:       "fake-ring",
		MIMEType:      agent.ViewMIMETypeJPEG,
	}
	return agent.NewEncodedImageView(meta, clean)
}

func TestStreamableHTTPGuardsAuthAndFrameEndpoints(t *testing.T) {
	sess := &fakeFrameViewSession{}
	server, err := NewWithOptions(sess, Options{AllowImageContent: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()

	// Fail closed on short bearer token.
	if _, _, err := server.StreamableHTTPHandler(StreamableHTTPConfig{BearerToken: []byte("too-short")}); err == nil {
		t.Fatal("expected short bearer token to be rejected")
	}

	token := []byte("bishop-secret-token-0123456789")
	handler, cleanup, err := server.StreamableHTTPHandler(StreamableHTTPConfig{
		BearerToken:       token,
		EnableFrameStream: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 1. Missing Authorization -> 401
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, want 401", resp.StatusCode)
	}

	// 2. Origin header -> 403 even with valid token
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/healthz", nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	req.Header.Set("Origin", "https://evil.example")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Origin header status = %d, want 403", resp.StatusCode)
	}

	// 3. Non-loopback Host header -> 403
	rec := httptest.NewRecorder()
	badHostReq := httptest.NewRequest(http.MethodGet, "http://evil.example/healthz", nil)
	badHostReq.Header.Set("Authorization", "Bearer "+string(token))
	handler.ServeHTTP(rec, badHostReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host status = %d, want 403", rec.Code)
	}

	// 4. Valid authenticated /healthz -> 200
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/healthz", nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid /healthz status = %d, want 200", resp.StatusCode)
	}

	// 5. Authenticated /v1/frame -> 200 image/jpeg, then unchanged -> 204
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/v1/frame?display_id=0&quality=70", nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != agent.ViewMIMETypeJPEG {
		t.Fatalf("/v1/frame status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	obsID := resp.Header.Get("X-RobotGo-Observation-ID")
	if obsID != "observation-42" {
		t.Fatalf("X-RobotGo-Observation-ID = %q", obsID)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/v1/frame?display_id=0&if_changed_since="+obsID, nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("unchanged /v1/frame status = %d, want 204", resp.StatusCode)
	}

	// 6. Authenticated SSE /v1/frames emits first frame then closes cleanly on cancel.
	sess.mu.Lock()
	sess.calls = 0
	sess.mu.Unlock()
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer sseCancel()
	req, _ = http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/v1/frames?display_id=0&fps=10", nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		_ = resp.Body.Close()
		t.Fatalf("/v1/frames status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(resp.Body)
	var dataLine string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			dataLine = strings.TrimPrefix(line, "data: ")
			sseCancel()
			break
		}
	}
	_ = resp.Body.Close()
	if dataLine == "" {
		t.Fatal("expected at least one SSE frame event")
	}
	var payload struct {
		ObservationID string `json:"observation_id"`
		Width         int    `json:"width"`
		Height        int    `json:"height"`
		MIMEType      string `json:"mime_type"`
		DataBase64    string `json:"data_base64"`
	}
	if err := json.Unmarshal([]byte(dataLine), &payload); err != nil {
		t.Fatalf("invalid SSE payload JSON: %v", err)
	}
	if payload.ObservationID != "observation-42" || payload.MIMEType != agent.ViewMIMETypeJPEG || payload.DataBase64 == "" {
		t.Fatalf("unexpected SSE payload: %+v", payload)
	}
}

func TestServeListenerUnixSocketWarmReconnect(t *testing.T) {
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
	sockPath := filepath.Join(dir, "m.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Skipf("unix socket unavailable: %v", err)
	}
	_ = os.Chmod(sockPath, 0o600)

	sess := &fakeFrameViewSession{}
	server, err := New(sess)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.ServeListener(ctx, ln) }()

	// Connect twice sequentially and confirm the warm session stays alive across reconnects.
	for attempt := 0; attempt < 2; attempt++ {
		conn, err := net.Dial("unix", sockPath)
		if err != nil {
			t.Fatalf("dial attempt %d: %v", attempt, err)
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "unix-client", Version: "1"}, nil)
		cs, err := client.Connect(ctx, &mcp.IOTransport{Reader: conn, Writer: conn}, nil)
		if err != nil {
			_ = conn.Close()
			t.Fatalf("connect attempt %d: %v", attempt, err)
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: ToolCapabilities})
		if err != nil || res.IsError {
			t.Fatalf("capabilities attempt %d: %+v, %v", attempt, res, err)
		}
		_ = cs.Close()
		_ = conn.Close()
	}

	cancel()
	if err := <-serveDone; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("ServeListener: %v", err)
	}
	sess.mu.Lock()
	closedCount := sess.closed
	sess.mu.Unlock()
	if closedCount < 1 {
		t.Fatalf("expected underlying agent session to close when ServeListener stops (closed=%d)", closedCount)
	}
}
