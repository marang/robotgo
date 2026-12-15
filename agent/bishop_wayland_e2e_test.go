//go:build linux && wayland && integration

package agent_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
	"go.izoone.com/robotgo/agent"
	"go.izoone.com/robotgo/agent/mcpserver"
)

// TestBishopWaylandLiveE2E validates the real Project Bishop stack end-to-end
// against an isolated headless Sway compositor (WAYLAND_DISPLAY set, DISPLAY
// unset, ROBOTGO_DISABLE_PORTAL=1).
func TestBishopWaylandLiveE2E(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_BISHOP_WAYLAND_E2E") != "1" {
		t.Skip("set ROBOTGO_REQUIRE_BISHOP_WAYLAND_E2E=1 inside isolated headless Sway to run live Wayland Bishop E2E")
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Fatal("WAYLAND_DISPLAY must be set for Wayland Bishop E2E")
	}
	if os.Getenv("DISPLAY") != "" {
		t.Fatalf("DISPLAY must be unset for Wayland-only E2E (got %q)", os.Getenv("DISPLAY"))
	}

	x, y, w, h, err := robotgo.GetDisplayBoundsE(0)
	if err != nil || w <= 0 || h <= 0 {
		t.Fatalf("GetDisplayBoundsE(0) = (%d,%d,%d,%d), %v", x, y, w, h, err)
	}

	policy := agent.Policy{
		AllowedOperations: []agent.Operation{
			agent.OperationObserve,
			agent.OperationView,
			agent.OperationWaitChange,
			agent.OperationWaitStable,
			agent.OperationMove,
			agent.OperationClick,
		},
		AllowedDisplayIDs:       []int{0},
		AllowedMouseButtons:     []agent.MouseButton{agent.MouseButtonLeft},
		AllowedViewFormats:      []agent.ViewFormat{agent.ViewFormatPNG, agent.ViewFormatJPEG},
		AllowFullDisplayView:    true,
		MaxActions:              50,
		MinActionIntervalMillis: 5,
		PaceActionInterval:      true,
		ActionTimeoutMillis:     3000,
		MaxBatchSteps:           8,
		MaxObservations:         50,
		MaxCapturePixels:        uint64(w) * uint64(h),
		MaxViewSourcePixels:     uint64(w) * uint64(h),
		MaxViewEncodedBytes:     8 * 1024 * 1024,
		MaxViewWidth:            w,
		MaxViewHeight:           h,
		MaxViews:                50,
		MaxConcurrentViews:      1,
		MinViewIntervalMillis:   1,
		ViewTimeoutMillis:       3000,
		MaxQueries:              20,
		WaitAttempts:            5,
		WaitIntervalMillis:      20,
		WaitTimeoutMillis:       2000,
		EnableDamageRing:        true,
		DamageRingSlots:         2,
		DamageRingDisplayID:     0,
		SessionTimeoutMillis:    30000,
	}

	session, err := agent.NewSession(agent.Config{Policy: policy})
	if err != nil {
		t.Fatalf("NewSession failed: %v", err)
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Errorf("Session.Close failed: %v", closeErr)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Live JPEG view + unchanged fast path.
	displayID := 0
	view1, err := session.View(ctx, agent.ViewRequest{
		FullDisplayID: &displayID,
		Format:        agent.ViewFormatJPEG,
		Quality:       75,
		MaxWidth:      min(w, 640),
		MaxHeight:     min(h, 360),
	})
	if err != nil {
		t.Fatalf("View #1 failed: %v", err)
	}
	obs1 := view1.Metadata.ObservationID
	jpgBytes, err := view1.TakeBytes()
	if err != nil || len(jpgBytes) == 0 {
		t.Fatalf("TakeBytes failed: len=%d err=%v", len(jpgBytes), err)
	}
	clear(jpgBytes)
	_ = view1.Close()

	time.Sleep(5 * time.Millisecond)
	view2, err := session.View(ctx, agent.ViewRequest{
		FullDisplayID:  &displayID,
		Format:         agent.ViewFormatJPEG,
		IfChangedSince: obs1,
		DiffThreshold:  0.005,
	})
	if err != nil {
		t.Fatalf("View #2 (IfChangedSince) failed: %v", err)
	}
	if !view2.Metadata.Unchanged {
		t.Logf("note: frame changed between view1 and view2 (obs=%s)", view2.Metadata.ObservationID)
	}
	_ = view2.Close()

	// 2. Compound batch with coordinate-targeted dwell click + trailing view.
	cx, cy := x+w/2, y+h/2
	batchRes, batchView, err := session.ExecuteBatch(ctx, agent.BatchRequest{
		Steps: []agent.BatchStep{
			{Action: &agent.ActionRequest{
				Operation: agent.OperationClick,
				Click: &agent.ClickAction{
					Button:      agent.MouseButtonLeft,
					X:           &cx,
					Y:           &cy,
					DisplayID:   &displayID,
					DwellMillis: 20,
				},
			}},
			{WaitMillis: 10},
		},
		TrailingView: &agent.ViewRequest{
			FullDisplayID:           &displayID,
			Format:                  agent.ViewFormatJPEG,
			Quality:                 70,
			MaxWidth:                min(w, 640),
			MaxHeight:               min(h, 360),
			RequireFreshAfterAction: true,
		},
	})
	if err != nil || batchRes.Status != agent.ActionSucceeded {
		t.Fatalf("ExecuteBatch failed: %+v, %v", batchRes, err)
	}
	if batchView != nil {
		_ = batchView.Close()
	}

	// 3. Event-driven WaitStable on quiet headless output.
	region := agent.CaptureRegion{X: x, Y: y, Width: min(w, 128), Height: min(h, 128), DisplayID: 0}
	stableRes, err := session.WaitStable(ctx, agent.WaitStableRequest{
		Region:        region,
		StableMillis:  60,
		NoiseFloor:    0.01,
		TimeoutMillis: 1500,
	})
	if err != nil || !stableRes.Matched {
		t.Fatalf("WaitStable failed: %+v, %v", stableRes, err)
	}

	// 4. Authenticated Streamable HTTP /healthz + /v1/frame over live session.
	server, err := mcpserver.NewWithOptions(session, mcpserver.Options{AllowImageContent: true})
	if err != nil {
		t.Fatalf("mcpserver.NewWithOptions: %v", err)
	}
	token := []byte("bishop-e2e-wayland-token-0123456")
	handler, cleanupToken, err := server.StreamableHTTPHandler(mcpserver.StreamableHTTPConfig{
		BearerToken:       token,
		EnableFrameStream: true,
	})
	if err != nil {
		t.Fatalf("StreamableHTTPHandler: %v", err)
	}
	defer cleanupToken()
	ts := httptest.NewServer(handler)
	defer ts.Close()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/frame?display_id=0&quality=70&max_width=320", nil)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/frame failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/frame status = %d, want 200", resp.StatusCode)
	}
}
