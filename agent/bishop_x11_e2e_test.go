//go:build linux && x11integration

package agent_test

import (
	"context"
	"os"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
	"go.izoone.com/robotgo/agent"
)

// TestBishopX11LiveE2E validates Project Bishop end-to-end against a real Xvfb
// X11 session (DISPLAY set, WAYLAND_DISPLAY unset).
func TestBishopX11LiveE2E(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_BISHOP_X11_E2E") != "1" {
		t.Skip("set ROBOTGO_REQUIRE_BISHOP_X11_E2E=1 under xvfb-run to run live X11 Bishop E2E")
	}
	if os.Getenv("DISPLAY") == "" {
		t.Fatal("DISPLAY must be set for X11 Bishop E2E")
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		t.Fatalf("WAYLAND_DISPLAY must be unset for X11 Bishop E2E (got %q)", os.Getenv("WAYLAND_DISPLAY"))
	}

	x, y, w, h, err := robotgo.GetDisplayBoundsE(0)
	if err != nil || w <= 0 || h <= 0 {
		t.Fatalf("GetDisplayBoundsE(0) = (%d,%d,%d,%d), %v", x, y, w, h, err)
	}

	policy := agent.Policy{
		AllowedOperations: []agent.Operation{
			agent.OperationObserve,
			agent.OperationView,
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
		MaxBatchSteps:           6,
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

	displayID := 0
	view1, err := session.View(ctx, agent.ViewRequest{
		FullDisplayID: &displayID,
		Format:        agent.ViewFormatJPEG,
		Quality:       75,
		MaxWidth:      min(w, 640),
		MaxHeight:     min(h, 360),
	})
	if err != nil {
		t.Fatalf("X11 View #1 failed: %v", err)
	}
	obs1 := view1.Metadata.ObservationID
	_ = view1.Close()

	time.Sleep(5 * time.Millisecond)
	view2, err := session.View(ctx, agent.ViewRequest{
		FullDisplayID:  &displayID,
		Format:         agent.ViewFormatJPEG,
		IfChangedSince: obs1,
		DiffThreshold:  0.005,
	})
	if err != nil {
		t.Fatalf("X11 View #2 (IfChangedSince) failed: %v", err)
	}
	if !view2.Metadata.Unchanged {
		t.Fatalf("expected quiet Xvfb View #2 to be unchanged")
	}
	_ = view2.Close()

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
					DwellMillis: 15,
				},
			}},
			{WaitMillis: 10},
		},
		TrailingView: &agent.ViewRequest{
			FullDisplayID: &displayID,
			Format:        agent.ViewFormatJPEG,
			Quality:       70,
			MaxWidth:      min(w, 640),
			MaxHeight:     min(h, 360),
		},
	})
	if err != nil || batchRes.Status != agent.ActionSucceeded {
		t.Fatalf("X11 ExecuteBatch failed: %+v, %v", batchRes, err)
	}
	if batchView != nil {
		_ = batchView.Close()
	}

	region := agent.CaptureRegion{X: x, Y: y, Width: min(w, 128), Height: min(h, 128), DisplayID: 0}
	stableRes, err := session.WaitStable(ctx, agent.WaitStableRequest{
		Region:        region,
		StableMillis:  50,
		NoiseFloor:    0.01,
		TimeoutMillis: 1500,
	})
	if err != nil || !stableRes.Matched || stableRes.UsedDamageRing {
		t.Fatalf("X11 WaitStable polling fallback failed: %+v, %v", stableRes, err)
	}

	intRes, err := session.Interrupt()
	if err != nil || !intRes.Interrupted {
		t.Fatalf("Interrupt failed: %+v, %v", intRes, err)
	}
}
