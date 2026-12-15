package agent

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
)

type fakeVisualJudgmentProvider struct {
	name      string
	model     string
	calls     int
	lastJPEG  []byte
	lastW     int
	lastH     int
	resp      VisualJudgmentProviderResponse
	err       error
	responder func(questions map[string]VisualJudgmentQuestion) (VisualJudgmentProviderResponse, error)
}

func (f *fakeVisualJudgmentProvider) Name() string  { return f.name }
func (f *fakeVisualJudgmentProvider) Model() string { return f.model }

func (f *fakeVisualJudgmentProvider) JudgeVisual(
	_ context.Context,
	imageJPEG []byte,
	width, height int,
	questions map[string]VisualJudgmentQuestion,
) (VisualJudgmentProviderResponse, error) {
	f.calls++
	f.lastJPEG = append([]byte(nil), imageJPEG...)
	f.lastW = width
	f.lastH = height
	if f.responder != nil {
		return f.responder(questions)
	}
	return f.resp, f.err
}

func visualJudgmentTestPolicy() Policy {
	p := damageTestPolicy()
	p.EnableDamageRing = false
	p.AllowedOperations = append(p.AllowedOperations, OperationJudgeVisual)
	p.AllowFullViewAnalysis = true
	p.MaxAnalysisPixels = 200 * 200
	p.MaxAnalyses = 20
	p.MaxConcurrentAnalyses = 1
	p.MinAnalysisIntervalMillis = 1
	p.AnalysisTimeoutMillis = 2000
	return p
}

func TestJudgeVisualZeroNetworkDefaultReturnsUnsupported(t *testing.T) {
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{0: {x: 0, y: 0, width: 100, height: 100}},
		},
	}
	session := newTestSession(t, visualJudgmentTestPolicy(), driver)
	region := CaptureRegion{X: 0, Y: 0, Width: 100, Height: 100, DisplayID: 0}
	view, err := session.View(context.Background(), ViewRequest{Region: &region, Format: ViewFormatJPEG})
	if err != nil {
		t.Fatalf("View failed: %v", err)
	}
	defer func() { _ = view.Close() }()

	_, err = session.JudgeVisual(context.Background(), VisualJudgmentRequest{
		ObservationID: view.Metadata.ObservationID,
		Questions: map[string]VisualJudgmentQuestion{
			"ready": {Kind: VisualJudgmentKindNoul, Instructions: "Is the menu ready?"},
		},
	})
	if !errors.Is(err, robotgo.ErrNotSupported) {
		t.Fatalf("expected ErrNotSupported with nil provider, got %v", err)
	}
}

func TestJudgeVisualBatchedNoulChoiceBoxPresenceGuardAndBatchVisualGuard(t *testing.T) {
	provider := &fakeVisualJudgmentProvider{
		name:  "typesafe-jev",
		model: "jev-1.14.0",
		resp: VisualJudgmentProviderResponse{
			Model: "jev-1.14.0",
			Answers: map[string]VisualJudgmentProviderAnswer{
				"has_button": {Kind: VisualJudgmentKindNoul, Probability: 0.96},
				"has_popup":  {Kind: VisualJudgmentKindNoul, Probability: 0.08},
				"screen_state": {
					Kind:          VisualJudgmentKindChoice,
					Choice:        "lobby",
					Confidence:    0.94,
					Probabilities: map[string]float64{"lobby": 0.94, "battle": 0.06},
				},
				"play_button": {
					Kind:       VisualJudgmentKindBox,
					Top:        0.20,
					Bottom:     0.40,
					Left:       0.10,
					Right:      0.50,
					Confidence: 0.91,
				},
				"popup_close": {
					Kind:       VisualJudgmentKindBox,
					Top:        0.10,
					Bottom:     0.20,
					Left:       0.80,
					Right:      0.90,
					Confidence: 0.85,
				},
			},
		},
	}

	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{0: {x: 10, y: 20, width: 100, height: 100}},
		},
		captureFn: func(r CaptureRegion) *image.RGBA {
			return solidRGBA(r.Width, r.Height, color.RGBA{R: 50, G: 100, B: 150, A: 255})
		},
	}
	policy, err := preparePolicy(visualJudgmentTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSessionWithOptions(policy, driver, availableCapabilities(), nil, nil, provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	region := CaptureRegion{X: 10, Y: 20, Width: 100, Height: 100, DisplayID: 0}
	view, err := session.View(context.Background(), ViewRequest{Region: &region, Format: ViewFormatJPEG})
	if err != nil {
		t.Fatalf("View failed: %v", err)
	}
	defer func() { _ = view.Close() }()

	res, err := session.JudgeVisual(context.Background(), VisualJudgmentRequest{
		ObservationID: view.Metadata.ObservationID,
		Questions: map[string]VisualJudgmentQuestion{
			"has_button": {Kind: VisualJudgmentKindNoul, Instructions: "Is the Play button visible?", MinConfidence: 0.8},
			"has_popup":  {Kind: VisualJudgmentKindNoul, Instructions: "Is an error popup visible?"},
			"screen_state": {
				Kind:          VisualJudgmentKindChoice,
				Instructions:  "Which screen is shown?",
				Criteria:      map[string]string{"lobby": "Main lobby", "battle": "Active combat"},
				MinConfidence: 0.7,
			},
			"play_button": {
				Kind:                   VisualJudgmentKindBox,
				Instructions:           "Locate the Play button.",
				MinConfidence:          0.7,
				PresenceQuestionID:     "has_button",
				MinPresenceProbability: 0.8,
			},
			"popup_close": {
				Kind:                   VisualJudgmentKindBox,
				Instructions:           "Locate the popup close button.",
				MinConfidence:          0.5,
				PresenceQuestionID:     "has_popup",
				MinPresenceProbability: 0.5,
			},
		},
	})
	if err != nil {
		t.Fatalf("JudgeVisual failed: %v", err)
	}
	if provider.calls != 1 || len(provider.lastJPEG) == 0 || provider.lastW != 100 || provider.lastH != 100 {
		t.Fatalf("unexpected provider invocation: calls=%d len=%d dims=%dx%d", provider.calls, len(provider.lastJPEG), provider.lastW, provider.lastH)
	}
	if err := validateMetadataFreeViewJPEG(provider.lastJPEG); err != nil {
		t.Fatalf("provider received JPEG with ancillary metadata: %v", err)
	}
	// Play button present -> projected relative to region (10,20,100x100): x=20..60 (w=40), y=40..60 (h=20).
	playAns := res.Answers["play_button"]
	if !playAns.Found || !playAns.Passed || playAns.Box == nil {
		t.Fatalf("expected play_button box found & passed, got %+v", playAns)
	}
	wantBox := CaptureRegion{X: 20, Y: 40, Width: 40, Height: 20, DisplayID: 0}
	if playAns.Box.Region != wantBox {
		t.Fatalf("play_button projected region = %+v, want %+v", playAns.Box.Region, wantBox)
	}
	// Popup absent (noul=0.08 < 0.5) -> Box ignored!
	popupAns := res.Answers["popup_close"]
	if popupAns.Found || popupAns.Box != nil || popupAns.Passed {
		t.Fatalf("expected absent popup_close box to be ignored, got %+v", popupAns)
	}
	// EvidenceID must be empty when AllowedTargetEvidenceSources is not configured (fail closed!).
	if res.EvidenceID != "" {
		t.Fatalf("expected empty EvidenceID when target evidence policy is unconfigured, got %q", res.EvidenceID)
	}

	// Test BatchVisualGuard: fails fast when Noul probability < MinConfidence.
	time.Sleep(2 * time.Millisecond)
	provider.responder = func(_ map[string]VisualJudgmentQuestion) (VisualJudgmentProviderResponse, error) {
		return VisualJudgmentProviderResponse{
			Model: "jev-1.14.0",
			Answers: map[string]VisualJudgmentProviderAnswer{
				"dialog_open": {Kind: VisualJudgmentKindNoul, Probability: 0.12},
			},
		}, nil
	}
	batchRes, _, batchErr := session.ExecuteBatch(context.Background(), BatchRequest{
		Steps: []BatchStep{
			{
				VisualGuard: &BatchVisualGuard{
					Region: &region,
					Questions: map[string]VisualJudgmentQuestion{
						"dialog_open": {Kind: VisualJudgmentKindNoul, Instructions: "Is dialog open?", MinConfidence: 0.75},
					},
				},
			},
			{
				Action: &ActionRequest{Operation: OperationMove, Move: &MoveAction{X: 15, Y: 25, DisplayID: 0}},
			},
		},
	})
	if !errors.Is(batchErr, ErrConditionNotMet) {
		t.Fatalf("expected ErrConditionNotMet from failing VisualGuard, got %+v, %v", batchRes, batchErr)
	}
	if batchRes.FailedStepIndex == nil || *batchRes.FailedStepIndex != 0 {
		t.Fatalf("expected batch to fail at step 0, got %+v", batchRes)
	}
	if driver.callCount() != 0 {
		t.Fatalf("expected Move after failing VisualGuard not to execute, got %d calls", driver.callCount())
	}
}
