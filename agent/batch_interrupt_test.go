package agent

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"
)

func batchTestPolicy() Policy {
	p := holdLeasePolicy(WindowTarget{AppID: "blender"})
	p.AllowedOperations = append(p.AllowedOperations,
		OperationClick,
		OperationDrag,
		OperationTypeText,
		OperationKeyChord,
		OperationObserve,
		OperationFindColor,
		OperationWaitColor,
		OperationOCR,
		OperationDetectElements,
	)
	p.AllowDoubleClick = true
	p.MaxBatchSteps = 16
	p.MaxTextRunes = 128
	p.MaxDragDistance = 1000
	p.MaxDragDurationMillis = 5_000
	p.MaxCapturePixels = 100 * 100
	p.MaxQueries = 20
	p.WaitAttempts = 3
	p.WaitIntervalMillis = 10
	p.WaitTimeoutMillis = 2_000
	p.AllowedViewFormats = []ViewFormat{ViewFormatPNG, ViewFormatJPEG}
	p.AllowedOCRLanguages = []string{"eng"}
	p.AllowFullViewAnalysis = true
	p.MaxAnalysisPixels = 100 * 100
	p.MaxOCRBoxes = 16
	p.MaxOCRTextBytes = 1024
	p.MaxVisualElements = 16
	p.MaxAnalyses = 10
	p.MaxConcurrentAnalyses = 1
	p.MinAnalysisIntervalMillis = 1
	p.AnalysisTimeoutMillis = 5_000
	p.PaceActionInterval = true
	p.MinActionIntervalMillis = 1
	return p
}

func TestClickWithCoordinatesAndDwell(t *testing.T) {
	driver := &fakeDriver{activeAppID: "blender"}
	policy, err := preparePolicy(batchTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// 1. Atomic move + dwell click.
	started := time.Now()
	res, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationClick,
		Confirmed: true,
		Click: &ClickAction{
			Button:      MouseButtonLeft,
			X:           intPtr(30),
			Y:           intPtr(40),
			DisplayID:   intPtr(0),
			DwellMillis: 30,
		},
	})
	elapsed := time.Since(started)
	if err != nil || res.Status != ActionSucceeded {
		t.Fatalf("dwell click = %+v, %v", res, err)
	}
	if elapsed < 25*time.Millisecond {
		t.Fatalf("dwell click elapsed = %v, want >= 25ms", elapsed)
	}
	calls := driver.recordedCalls()
	if len(calls) != 3 ||
		calls[0].operation != OperationMove || calls[0].x != 30 || calls[0].y != 40 ||
		calls[1].operation != OperationDrag || calls[1].button != MouseButtonLeft || !calls[1].down ||
		calls[2].operation != OperationDrag || calls[2].button != MouseButtonLeft || calls[2].down {
		t.Fatalf("dwell click calls = %+v, want move -> mouse down -> mouse up", calls)
	}

	// 2. Partial coordinates rejected as invalid input.
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationClick,
		Confirmed: true,
		Click:     &ClickAction{Button: MouseButtonLeft, X: intPtr(10)},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorInvalidInput {
		t.Fatalf("partial click coords err = %v, want invalid-input", err)
	}

	// 3. Out-of-bounds click coordinate rejected as policy-denied without moving.
	before := driver.callCount()
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationClick,
		Confirmed: true,
		Click: &ClickAction{
			Button: MouseButtonLeft, X: intPtr(9999), Y: intPtr(10), DisplayID: intPtr(0),
		},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
		t.Fatalf("oob click err = %v, want policy-denied", err)
	}
	if driver.callCount() != before {
		t.Fatalf("oob click reached driver: calls %d -> %d", before, driver.callCount())
	}
}

func TestKeyChordDwellAndRepeat(t *testing.T) {
	driver := &fakeDriver{activeAppID: "blender"}
	policy, err := preparePolicy(batchTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	started := time.Now()
	res, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationKeyChord,
		Confirmed: true,
		KeyChord: &KeyChordAction{
			Key:                  "space",
			DwellMillis:          15,
			Repeat:               3,
			RepeatIntervalMillis: 10,
		},
	})
	elapsed := time.Since(started)
	if err != nil || res.Status != ActionSucceeded {
		t.Fatalf("repeat dwell chord = %+v, %v", res, err)
	}
	if elapsed < 50*time.Millisecond {
		t.Fatalf("repeat dwell chord elapsed = %v, want >= 50ms", elapsed)
	}
	var keyCalls []driverCall
	for _, c := range driver.recordedCalls() {
		if c.operation == OperationKeyChord && c.text == "" {
			keyCalls = append(keyCalls, c)
		}
	}
	if len(keyCalls) != 6 {
		t.Fatalf("repeat=3 key toggle calls = %d, want 6 (3 down/up pairs): %+v", len(keyCalls), keyCalls)
	}
	for i := 0; i < 6; i += 2 {
		if !keyCalls[i].down || keyCalls[i+1].down {
			t.Fatalf("key toggle pair %d = (%v, %v), want (down, up)", i/2, keyCalls[i].down, keyCalls[i+1].down)
		}
	}

	// repeat_interval_ms without repeat > 1 rejected.
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationKeyChord,
		Confirmed: true,
		KeyChord:  &KeyChordAction{Key: "space", Repeat: 1, RepeatIntervalMillis: 20},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorInvalidInput {
		t.Fatalf("repeat=1 with interval err = %v, want invalid-input", err)
	}
}

func TestCooperativeActionRatePacing(t *testing.T) {
	driver := &fakeDriver{activeAppID: "blender"}
	pol := batchTestPolicy()
	pol.MinActionIntervalMillis = 40
	pol.PaceActionInterval = true
	policy, err := preparePolicy(pol)
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	if _, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0},
	}); err != nil {
		t.Fatalf("first move err = %v", err)
	}
	started := time.Now()
	if _, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 20, Y: 20, DisplayID: 0},
	}); err != nil {
		t.Fatalf("paced second move err = %v", err)
	}
	if elapsed := time.Since(started); elapsed < 30*time.Millisecond {
		t.Fatalf("paced second move elapsed = %v, want >= 30ms", elapsed)
	}
}

func TestExecuteBatchWithHoldAliasesTrailingViewAndFailFastCleanup(t *testing.T) {
	driver := &fakeDriver{
		activeAppID:   "blender",
		captureImages: []image.Image{solidTestImage(100, 100)},
	}
	policy, err := preparePolicy(batchTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	req := BatchRequest{
		Steps: []BatchStep{
			{
				HoldAlias: "orbit",
				Action: &ActionRequest{
					Operation: OperationHoldAcquire,
					Confirmed: true,
					HoldAcquire: &HoldAcquireAction{
						Kind:           HoldTargetMouseButton,
						Button:         MouseButtonMiddle,
						DurationMillis: 5_000,
						StartX:         intPtr(20),
						StartY:         intPtr(20),
						DisplayID:      intPtr(0),
					},
				},
			},
			{
				Action: &ActionRequest{
					Operation: OperationMoveRelative,
					Confirmed: true,
					MoveRelative: &MoveRelativeAction{
						DX:            40,
						DY:            -15,
						RequireHoldID: "$hold:orbit",
					},
				},
			},
			{WaitMillis: 10},
			{
				Action: &ActionRequest{
					Operation:   OperationHoldRelease,
					HoldRelease: &HoldReleaseAction{HoldID: "$hold:orbit"},
				},
			},
			{
				Action: &ActionRequest{
					Operation: OperationClick,
					Confirmed: true,
					Click: &ClickAction{
						Button:      MouseButtonLeft,
						X:           intPtr(50),
						Y:           intPtr(50),
						DisplayID:   intPtr(0),
						DwellMillis: 10,
					},
				},
			},
		},
		TrailingView: &ViewRequest{
			FullDisplayID: intPtr(0),
			Format:        ViewFormatJPEG,
			Quality:       75,
		},
	}

	// DryRun succeeds without invoking driver input mutations.
	dryRes, err := session.DryRunBatch(t.Context(), req)
	if err != nil || dryRes.Status != ActionPlanned || len(dryRes.Steps) != 5 {
		t.Fatalf("DryRunBatch = %+v, %v", dryRes, err)
	}

	// Execute runs all 5 steps + trailing JPEG view in one call.
	execRes, view, err := session.ExecuteBatch(t.Context(), req)
	if err != nil || execRes.Status != ActionSucceeded || len(execRes.Steps) != 5 {
		t.Fatalf("ExecuteBatch = %+v, %v", execRes, err)
	}
	if view == nil || execRes.View == nil || execRes.View.MIMEType != ViewMIMETypeJPEG {
		t.Fatalf("trailing view = %v, meta=%+v", view, execRes.View)
	}
	_ = view.Close()

	// Fail-fast abort releases batch-acquired holds deterministically.
	failReq := BatchRequest{
		Steps: []BatchStep{
			{
				HoldAlias: "shift",
				Action: &ActionRequest{
					Operation: OperationHoldAcquire,
					Confirmed: true,
					HoldAcquire: &HoldAcquireAction{
						Kind:           HoldTargetModifier,
						Modifier:       KeyModifierShift,
						DurationMillis: 5_000,
					},
				},
			},
			{
				Action: &ActionRequest{
					Operation: OperationMove,
					Move:      &MoveAction{X: 9999, Y: 9999, DisplayID: 0}, // out of bounds -> fails
				},
			},
			{
				Action: &ActionRequest{
					Operation: OperationClick,
					Confirmed: true,
					Click:     &ClickAction{Button: MouseButtonLeft},
				},
			},
		},
	}
	failRes, failView, failErr := session.ExecuteBatch(t.Context(), failReq)
	if failErr == nil || failView != nil || failRes.Status != ActionFailed {
		t.Fatalf("fail-fast batch = %+v, view=%v, err=%v", failRes, failView, failErr)
	}
	if failRes.FailedStepIndex == nil || *failRes.FailedStepIndex != 1 {
		t.Fatalf("FailedStepIndex = %v, want 1", failRes.FailedStepIndex)
	}
	if failRes.ReleasedHolds != 1 {
		t.Fatalf("ReleasedHolds = %d, want 1", failRes.ReleasedHolds)
	}
	if len(failRes.Steps) != 2 {
		t.Fatalf("fail-fast executed %d steps, want 2 (stopped before step 2)", len(failRes.Steps))
	}
	session.dispatchMu.Lock()
	remainingHolds := len(session.activeHolds)
	remainingPressed := len(session.pressedInputs)
	session.dispatchMu.Unlock()
	if remainingHolds != 0 || remainingPressed != 0 {
		t.Fatalf("batch cleanup left holds=%d pressed=%d", remainingHolds, remainingPressed)
	}
}

func TestSessionInterruptPreemptsBatchAndReleasesHoldsPromptly(t *testing.T) {
	driver := &fakeDriver{activeAppID: "blender"}
	policy, err := preparePolicy(batchTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	holdAcquired := make(chan struct{})
	driver.callHook = func(call driverCall) {
		if call.operation == OperationDrag && call.down {
			select {
			case <-holdAcquired:
			default:
				close(holdAcquired)
			}
		}
	}

	batchDone := make(chan BatchResult, 1)
	batchErrCh := make(chan error, 1)
	go func() {
		res, view, err := session.ExecuteBatch(t.Context(), BatchRequest{
			Steps: []BatchStep{
				{
					HoldAlias: "h1",
					Action: &ActionRequest{
						Operation: OperationHoldAcquire,
						Confirmed: true,
						HoldAcquire: &HoldAcquireAction{
							Kind:           HoldTargetMouseButton,
							Button:         MouseButtonRight,
							DurationMillis: 10_000,
						},
					},
				},
				{WaitMillis: 5_000},
			},
		})
		if view != nil {
			_ = view.Close()
		}
		batchDone <- res
		batchErrCh <- err
	}()

	<-holdAcquired
	// Give the batch a moment to enter WaitMillis.
	time.Sleep(15 * time.Millisecond)

	started := time.Now()
	intRes, intErr := session.Interrupt()
	intElapsed := time.Since(started)
	if intErr != nil || !intRes.Interrupted {
		t.Fatalf("Interrupt() = %+v, %v", intRes, intErr)
	}
	if intElapsed > 100*time.Millisecond {
		t.Fatalf("Interrupt() took %v, want prompt preemption", intElapsed)
	}

	select {
	case bRes := <-batchDone:
		bErr := <-batchErrCh
		if !errors.Is(bErr, ErrInterrupted) || !bRes.Interrupted {
			t.Fatalf("interrupted batch = %+v, %v; want ErrInterrupted", bRes, bErr)
		}
	case <-time.After(time.Second):
		t.Fatal("ExecuteBatch did not exit promptly after Interrupt()")
	}

	session.dispatchMu.Lock()
	holdsLeft := len(session.activeHolds)
	pressedLeft := len(session.pressedInputs)
	session.dispatchMu.Unlock()
	if holdsLeft != 0 || pressedLeft != 0 {
		t.Fatalf("after Interrupt(): holds=%d pressed=%d, want 0/0", holdsLeft, pressedLeft)
	}
}

type blockingOCRAnalyzer struct {
	started chan struct{}
	release chan struct{}
}

func (a *blockingOCRAnalyzer) Analyze(ctx context.Context, _ *image.RGBA, _ []string) ([]rawOCRBox, error) {
	select {
	case <-a.started:
	default:
		close(a.started)
	}
	select {
	case <-a.release:
		return []rawOCRBox{{text: []byte("OK"), bounds: image.Rect(1, 1, 10, 10), confidence: 0.99}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestDetachedOCRAndFindColorDoNotBlockActionExecution(t *testing.T) {
	driver := &fakeDriver{
		activeAppID:   "blender",
		captureImages: []image.Image{solidTestImage(100, 100)},
	}
	policy, err := preparePolicy(batchTestPolicy())
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	blocker := &blockingOCRAnalyzer{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	session.ocrAnalyzer = blocker
	session.ocrBackend = OCRAnalysisBackend
	session.ocrModel = OCRAnalysisModel
	for i := range session.catalog.Operations {
		if session.catalog.Operations[i].Operation == OperationOCR {
			session.catalog.Operations[i].Available = true
			session.catalog.Operations[i].PolicyAllowed = true
		}
	}

	view, err := session.View(t.Context(), ViewRequest{FullDisplayID: intPtr(0)})
	if err != nil {
		t.Fatalf("View() = %v", err)
	}
	obsID := view.Metadata.ObservationID
	_ = view.Close()

	ocrDone := make(chan error, 1)
	go func() {
		_, err := session.OCR(t.Context(), OCRRequest{
			ObservationID: obsID,
			Region:        CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 50, Height: 50},
			Languages:     []string{"eng"},
		})
		ocrDone <- err
	}()

	<-blocker.started

	// While OCR is blocked in CPU analysis, Execute and FindColor must complete immediately!
	moveDone := make(chan error, 1)
	go func() {
		_, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationMove,
			Move:      &MoveAction{X: 12, Y: 34, DisplayID: 0},
		})
		moveDone <- err
	}()
	select {
	case err := <-moveDone:
		if err != nil {
			t.Fatalf("concurrent Execute while OCR blocked failed: %v", err)
		}
	case <-time.After(250 * time.Millisecond):
		close(blocker.release)
		t.Fatal("Execute blocked behind detached OCR on retained observation")
	}

	findRes, findErr := session.FindColor(t.Context(), FindColorRequest{
		ObservationID: obsID,
		Condition:     ColorCondition{Red: 12, Green: 34, Blue: 56, Tolerance: 0.05},
	})
	if findErr != nil || findRes.Status != ConditionMatched {
		close(blocker.release)
		t.Fatalf("concurrent FindColor while OCR blocked = %+v, %v", findRes, findErr)
	}

	close(blocker.release)
	if err := <-ocrDone; err != nil {
		t.Fatalf("OCR completion error = %v", err)
	}
}
