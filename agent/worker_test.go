package agent

import (
	"context"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
)

type countingWorkerDriver struct {
	fakeDriver
	mu             sync.Mutex
	tids           []int
	boundsCalls    atomic.Int32
	capCalls       atomic.Int32
	moveCalls      atomic.Int32
	blockMove      chan struct{}
	moveEntered    chan struct{}
	activeInDriver atomic.Int32
	maxConcurrent  atomic.Int32
}

func (d *countingWorkerDriver) recordCall() func() {
	cur := d.activeInDriver.Add(1)
	for {
		prev := d.maxConcurrent.Load()
		if cur <= prev || d.maxConcurrent.CompareAndSwap(prev, cur) {
			break
		}
	}
	if tid := currentOSThreadID(); tid > 0 {
		d.mu.Lock()
		d.tids = append(d.tids, tid)
		d.mu.Unlock()
	}
	return func() {
		d.activeInDriver.Add(-1)
	}
}

func (d *countingWorkerDriver) DisplayBounds(displayID int) (displayBounds, error) {
	defer d.recordCall()()
	d.boundsCalls.Add(1)
	return displayBounds{x: 0, y: 0, width: 100, height: 100}, nil
}

func (d *countingWorkerDriver) MoveImmediate(x, y, displayID int) error {
	defer d.recordCall()()
	d.moveCalls.Add(1)
	if d.moveEntered != nil {
		select {
		case d.moveEntered <- struct{}{}:
		default:
		}
	}
	if d.blockMove != nil {
		<-d.blockMove
	}
	return nil
}

func (d *countingWorkerDriver) ClickImmediate(button MouseButton, double bool) error {
	defer d.recordCall()()
	return nil
}

func (d *countingWorkerDriver) ScrollImmediate(deltaX, deltaY int) error {
	defer d.recordCall()()
	return nil
}

func (d *countingWorkerDriver) ToggleMouse(button MouseButton, down bool) error {
	defer d.recordCall()()
	return nil
}

func (d *countingWorkerDriver) ActiveWindowIdentity() (robotgo.ActiveWindowIdentity, error) {
	defer d.recordCall()()
	return robotgo.ActiveWindowIdentity{AppID: "test-app", Title: "Test"}, nil
}

func (d *countingWorkerDriver) RuntimeCapabilities() robotgo.RuntimeCapabilities {
	d.capCalls.Add(1)
	return availableCapabilities()
}

func TestOSThreadWorkerPinsSingleThreadAcrossActionsAndHoldAutoRelease(t *testing.T) {
	policy := Policy{
		AllowedOperations: []Operation{
			OperationMove, OperationClick, OperationHoldAcquire, OperationHoldRelease,
		},
		AllowedDisplayIDs:       []int{0},
		AllowedMouseButtons:     []MouseButton{MouseButtonLeft},
		AllowUnscopedFocus:      true,
		MaxActions:              10,
		MinActionIntervalMillis: 1,
		SessionTimeoutMillis:    10_000,
		MaxHoldMillis:           5_000,
		MaxConcurrentHolds:      2,
		ActionTimeoutMillis:     1_000,
	}
	driver := &countingWorkerDriver{}
	session := newTestSession(t, policy, driver)
	now := time.Unix(400, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}

	if _, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0},
	}); err != nil {
		t.Fatalf("move: %v", err)
	}

	x, y, displayID := 20, 20, 0
	holdRes, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetMouseButton,
			Button:         MouseButtonLeft,
			DurationMillis: 25,
			StartX:         &x,
			StartY:         &y,
			DisplayID:      &displayID,
		},
	})
	if err != nil || holdRes.Hold == nil {
		t.Fatalf("hold.acquire = (%+v, %v)", holdRes, err)
	}

	// Wait for time.AfterFunc timer goroutine to auto-release the hold via the pinned worker.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		session.dispatchMu.Lock()
		remaining := len(session.activeHolds)
		session.dispatchMu.Unlock()
		if remaining == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := session.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := driver.maxConcurrent.Load(); got != 1 {
		t.Fatalf("max concurrent native calls = %d, want 1", got)
	}
	driver.mu.Lock()
	tids := append([]int(nil), driver.tids...)
	driver.mu.Unlock()
	if len(tids) > 0 {
		for i, tid := range tids {
			if tid != tids[0] {
				t.Fatalf("native call %d ran on OS thread %d, want pinned thread %d (all=%v)", i, tid, tids[0], tids)
			}
		}
	}
}

func TestOSThreadWorkerHungMutationFailsClosedAndCloseDoesNotDeadlock(t *testing.T) {
	policy := Policy{
		AllowedOperations:   []Operation{OperationMove},
		AllowedDisplayIDs:   []int{0},
		MaxActions:          5,
		ActionTimeoutMillis: 25,
	}
	releaseC := make(chan struct{})
	defer close(releaseC)
	driver := &countingWorkerDriver{
		blockMove:   releaseC,
		moveEntered: make(chan struct{}, 1),
	}
	session := newTestSession(t, policy, driver)

	start := time.Now()
	res, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0},
	})
	if !hasErrorCode(err, ErrorTimedOut) || res.Status != ActionUnverified {
		t.Fatalf("hung move = (%+v, %v), want timed-out/unverified", res, err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("hung move took %s, expected prompt action_timeout_ms abort", elapsed)
	}
	<-driver.moveEntered

	// Follow-up mutation must fail closed immediately without touching the wedged driver again.
	res2, err2 := session.Execute(context.Background(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 15, Y: 15, DisplayID: 0},
	})
	if !hasErrorCode(err2, ErrorTimedOut) {
		t.Fatalf("follow-up on wedged worker = (%+v, %v), want timed-out", res2, err2)
	}
	if got := driver.moveCalls.Load(); got != 1 {
		t.Fatalf("moveCalls on wedged worker = %d, want 1 (must not race hung C call)", got)
	}

	// Session.Close must return promptly even while the hung C call is still blocked.
	closeDone := make(chan error, 1)
	go func() {
		closeDone <- session.Close()
	}()
	select {
	case closeErr := <-closeDone:
		if closeErr != nil {
			t.Fatalf("Close with wedged worker (no pressed inputs) = %v, want nil", closeErr)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Session.Close deadlocked on wedged OS-thread worker")
	}
}

func TestSessionCachesRuntimeDiagnosticsAcrossObservations(t *testing.T) {
	policy := Policy{
		AllowedOperations: []Operation{OperationObserve, OperationWaitColor},
		AllowedDisplayIDs: []int{0},
		MaxObservations:   6,
		MaxCapturePixels:  16,
		MaxQueries:        4,
		WaitAttempts:      1,
		WaitTimeoutMillis: 1_000,
	}
	driver := &countingWorkerDriver{}
	driver.captureImages = []image.Image{syntheticCapture(2, 2, 40), syntheticCapture(2, 2, 40)}
	session := newTestSession(t, policy, driver)

	obs, err := session.Observe(context.Background(), ObserveRequest{
		Capture: &CaptureRegion{Width: 2, Height: 2, DisplayID: 0},
	})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(obs.Diagnostics.Features) == 0 {
		t.Fatal("Observe returned empty cached diagnostics")
	}
	// Mutating returned slice must not corrupt session cache.
	obs.Diagnostics.Features[0].Name = "mutated"

	waitRes, err := session.WaitColor(context.Background(), WaitColorRequest{
		Region:    CaptureRegion{Width: 2, Height: 2, DisplayID: 0},
		Condition: ColorCondition{Tolerance: 1},
	})
	if err != nil || waitRes.Status != ConditionMatched {
		t.Fatalf("WaitColor = (%+v, %v)", waitRes, err)
	}
	obs2, err := session.Observe(context.Background(), ObserveRequest{})
	if err != nil {
		t.Fatalf("Observe 2: %v", err)
	}
	if obs2.Diagnostics.Features[0].Name == "mutated" {
		t.Fatal("cached RuntimeDiagnostics slice was not defensively cloned")
	}
	if got := driver.capCalls.Load(); got != 0 {
		t.Fatalf("RuntimeCapabilities() called %d times during Observe/WaitColor, want 0 (cached)", got)
	}
}

func TestDeduplicatedDisplayBoundsAcrossViewScrollDragAndHoldAcquire(t *testing.T) {
	policy := viewPolicy()
	policy.AllowFullDisplayView = true
	policy.AllowedViewRegions = nil
	policy.MaxViewSourcePixels = 10_000
	policy.MaxViewWidth = 100
	policy.MaxViewHeight = 100
	policy.AllowedOperations = append(policy.AllowedOperations,
		OperationScroll, OperationDrag, OperationHoldAcquire, OperationHoldRelease,
	)
	policy.AllowedMouseButtons = []MouseButton{MouseButtonLeft}
	policy.AllowUnscopedFocus = true
	policy.MaxActions = 10
	policy.MinActionIntervalMillis = 1
	policy.SessionTimeoutMillis = 10_000
	policy.MaxScrollEvents = 2
	policy.MaxScrollDistance = 100
	policy.MaxDragDistance = 100
	policy.MaxDragDurationMillis = 1_000
	policy.MaxHoldMillis = 5_000
	policy.MaxConcurrentHolds = 2

	driver := &countingWorkerDriver{}
	driver.captureImages = []image.Image{syntheticCapture(100, 100, 12)}
	session := newTestSession(t, policy, driver)
	now := time.Unix(500, 0).UTC()
	session.now = func() time.Time {
		now = now.Add(5 * time.Millisecond)
		return now
	}

	displayID := 0
	view, err := session.View(context.Background(), ViewRequest{FullDisplayID: &displayID})
	if err != nil {
		t.Fatalf("full-display View: %v", err)
	}
	_ = view.Close()
	if got := driver.boundsCalls.Swap(0); got != 1 {
		t.Fatalf("full-display View DisplayBounds calls = %d, want 1", got)
	}

	if _, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationScroll,
		Scroll:    &ScrollAction{TargetX: 10, TargetY: 10, DeltaY: 1, Events: 1, DisplayID: 0},
	}); err != nil {
		t.Fatalf("Scroll: %v", err)
	}
	if got := driver.boundsCalls.Swap(0); got != 1 {
		t.Fatalf("Scroll DisplayBounds calls = %d, want 1", got)
	}

	if _, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationDrag,
		Confirmed: true,
		Drag: &DragAction{
			StartX: 10, StartY: 10, EndX: 20, EndY: 20,
			DisplayID: 0, Button: MouseButtonLeft, DurationMillis: 10,
		},
	}); err != nil {
		t.Fatalf("Drag: %v", err)
	}
	if got := driver.boundsCalls.Swap(0); got != 1 {
		t.Fatalf("Drag DisplayBounds calls = %d, want 1", got)
	}

	sx, sy := 15, 15
	holdRes, err := session.Execute(context.Background(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind: HoldTargetMouseButton, Button: MouseButtonLeft,
			DurationMillis: 500, StartX: &sx, StartY: &sy, DisplayID: &displayID,
		},
	})
	if err != nil {
		t.Fatalf("HoldAcquire: %v", err)
	}
	if got := driver.boundsCalls.Swap(0); got != 1 {
		t.Fatalf("HoldAcquire DisplayBounds calls = %d, want 1", got)
	}
	if _, err := session.Execute(context.Background(), ActionRequest{
		Operation:   OperationHoldRelease,
		HoldRelease: &HoldReleaseAction{HoldID: holdRes.Hold.HoldID},
	}); err != nil {
		t.Fatalf("HoldRelease: %v", err)
	}
}
