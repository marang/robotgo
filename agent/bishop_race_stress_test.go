package agent

import (
	"context"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"
)

// TestBishopRaceStress exercises concurrent View (damage ring), ExecuteBatch,
// Interrupt, detached FindColor/JudgeVisual, and WaitChange/WaitStable under
// go test -race to verify lock ordering, zero races, and deterministic cleanup.
func TestBishopRaceStress(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{0: {x: 0, y: 0, width: 80, height: 80}},
		},
		stream: stream,
	}
	provider := &fakeVisualJudgmentProvider{
		name:  "stress-provider",
		model: "stress-v1",
		resp: VisualJudgmentProviderResponse{
			Model: "stress-v1",
			Answers: map[string]VisualJudgmentProviderAnswer{
				"ok": {Kind: VisualJudgmentKindNoul, Probability: 0.9},
			},
		},
	}

	p := visualJudgmentTestPolicy()
	p.EnableDamageRing = true
	p.DamageRingSlots = 3
	p.DamageRingDisplayID = 0
	p.AllowedOperations = append(p.AllowedOperations, OperationFindColor, OperationHoldAcquire, OperationHoldRelease)
	p.MaxActions = 500
	p.MaxViews = 500
	p.MaxObservations = 500
	p.MaxQueries = 500
	p.MaxAnalyses = 500
	p.MinActionIntervalMillis = 1
	p.MinViewIntervalMillis = 1
	p.MinAnalysisIntervalMillis = 1
	p.PaceActionInterval = true
	p.MaxHoldMillis = 2000
	p.MaxConcurrentHolds = 2
	p.AllowUnscopedFocus = true
	p.AllowedMouseButtons = []MouseButton{MouseButtonLeft}
	p.MaxBatchSteps = 8

	policy, err := preparePolicy(p)
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionWithOptions(policy, driver, availableCapabilities(), nil, nil, provider)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	ring := session.ensureDamageRing(context.Background(), 0)
	if ring == nil {
		t.Fatal("expected damage ring")
	}
	stream.push(solidRGBA(80, 80, color.RGBA{R: 10, G: 20, B: 30, A: 255}), image.Rect(0, 0, 80, 80), true, time.Now())
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 40, Height: 40, DisplayID: 0}
	seedView, err := session.View(context.Background(), ViewRequest{Region: &region, Format: ViewFormatJPEG})
	if err != nil {
		t.Fatalf("seed View failed: %v", err)
	}
	seedObsID := seedView.Metadata.ObservationID
	_ = seedView.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	// Goroutine 1: continuously push damage frames.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := uint8(0); ctx.Err() == nil; i++ {
			stream.push(
				solidRGBA(80, 80, color.RGBA{R: i, G: 20, B: 30, A: 255}),
				image.Rect(0, 0, 40, 40),
				false,
				time.Now(),
			)
			time.Sleep(5 * time.Millisecond)
		}
	}()

	// Goroutine 2: hammer View + ExecuteBatch.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			v, err := session.View(ctx, ViewRequest{
				Region:                  &region,
				Format:                  ViewFormatJPEG,
				RequireFreshAfterAction: true,
			})
			if err == nil && v != nil {
				_ = v.Close()
			}
			_, bv, _ := session.ExecuteBatch(ctx, BatchRequest{
				Steps: []BatchStep{
					{Action: &ActionRequest{Operation: OperationMove, Move: &MoveAction{X: 10, Y: 10, DisplayID: 0}}},
					{WaitMillis: 5},
				},
			})
			if bv != nil {
				_ = bv.Close()
			}
			time.Sleep(3 * time.Millisecond)
		}
	}()

	// Goroutine 3: out-of-band Interrupts + WaitChange.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			_, _ = session.Interrupt()
			_, _ = session.WaitChange(ctx, WaitChangeRequest{
				Region:        region,
				MinDiff:       0.01,
				TimeoutMillis: 40,
			})
			time.Sleep(4 * time.Millisecond)
		}
	}()

	// Goroutine 4: detached FindColor + JudgeVisual concurrent with mutations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			_, _ = session.FindColor(ctx, FindColorRequest{
				ObservationID: seedObsID,
				Condition: ColorCondition{
					Red: 10, Green: 20, Blue: 30, Tolerance: 0.05,
				},
			})
			_, _ = session.JudgeVisual(ctx, VisualJudgmentRequest{
				ObservationID: seedObsID,
				Questions: map[string]VisualJudgmentQuestion{
					"ok": {Kind: VisualJudgmentKindNoul, Instructions: "Is ok?"},
				},
			})
			time.Sleep(4 * time.Millisecond)
		}
	}()

	wg.Wait()
	if err := session.Close(); err != nil {
		t.Fatalf("Session.Close after race stress failed: %v", err)
	}
}
