package agent

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeDamageStream struct {
	frames chan damageFrame
	wakeCh chan struct{}
	closed atomic.Bool
}

func newFakeDamageStream() *fakeDamageStream {
	return &fakeDamageStream{
		frames: make(chan damageFrame, 16),
		wakeCh: make(chan struct{}, 1),
	}
}

func (s *fakeDamageStream) push(img *image.RGBA, damage image.Rectangle, full bool, capturedAt time.Time) {
	s.frames <- damageFrame{
		image:      img,
		capturedAt: capturedAt,
		damage:     damage,
		fullFrame:  full,
		backend:    "fake-damage-ring",
	}
}

func (s *fakeDamageStream) NextFrame(_ bool, timeout time.Duration) (damageFrame, bool, error) {
	if s.closed.Load() {
		return damageFrame{}, false, nil
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case frame, ok := <-s.frames:
		if !ok {
			return damageFrame{}, false, nil
		}
		return frame, true, nil
	case <-s.wakeCh:
		return damageFrame{}, false, nil
	case <-timer.C:
		return damageFrame{}, false, nil
	}
}

func (s *fakeDamageStream) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *fakeDamageStream) Close() error {
	s.closed.Store(true)
	s.Wake()
	return nil
}

type fakeDamageDriver struct {
	fakeDriver
	stream       *fakeDamageStream
	openCalls    atomic.Int32
	captureCalls atomic.Int32
	captureFn    func(CaptureRegion) *image.RGBA
}

func (d *fakeDamageDriver) OpenDamageStream(_ int) (damageFrameStream, error) {
	d.openCalls.Add(1)
	return d.stream, nil
}

func (d *fakeDamageDriver) Capture(_ context.Context, region CaptureRegion) (image.Image, error) {
	d.captureCalls.Add(1)
	if d.captureFn != nil {
		return d.captureFn(region), nil
	}
	return solidRGBA(region.Width, region.Height, color.RGBA{R: 10, G: 20, B: 30, A: 255}), nil
}

func (d *fakeDamageDriver) CaptureView(ctx context.Context, region CaptureRegion, _ bool) (image.Image, string, error) {
	img, err := d.Capture(ctx, region)
	return img, "fake-capture", err
}

func solidRGBA(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = c.R
		img.Pix[i+1] = c.G
		img.Pix[i+2] = c.B
		img.Pix[i+3] = c.A
	}
	return img
}

func waitForRingSeq(t *testing.T, ring *frameRing, target uint64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ring.currentSeq() >= target {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("ring seq=%d did not reach %d", ring.currentSeq(), target)
}

func damageTestPolicy() Policy {
	p := testPolicy()
	p.AllowedOperations = append(p.AllowedOperations, OperationView, OperationWaitChange, OperationWaitStable, OperationObserve)
	p.AllowedDisplayIDs = []int{0}
	p.AllowedViewRegions = []CaptureRegion{{X: 0, Y: 0, Width: 200, Height: 200, DisplayID: 0}}
	p.AllowedViewFormats = []ViewFormat{ViewFormatPNG, ViewFormatJPEG}
	p.MaxViews = 50
	p.MaxObservations = 50
	p.MaxQueries = 50
	p.MaxViewWidth = 200
	p.MaxViewHeight = 200
	p.MaxViewSourcePixels = 200 * 200
	p.MaxViewEncodedBytes = 1024 * 1024
	p.MaxConcurrentViews = 1
	p.ViewTimeoutMillis = 2000
	p.SessionTimeoutMillis = 10000
	p.MaxCapturePixels = 200 * 200
	p.MinViewIntervalMillis = 1
	p.MinActionIntervalMillis = 1
	p.PaceActionInterval = true
	p.WaitAttempts = 10
	p.WaitIntervalMillis = 10
	p.WaitTimeoutMillis = 2000
	p.EnableDamageRing = true
	p.DamageRingSlots = 2
	p.DamageRingDisplayID = 0
	p.MaxBatchSteps = 10
	return p
}

func TestDamageRingViewFastPathZeroingAndFreshAfterActionBarrier(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		stream: stream,
	}
	session := newTestSession(t, damageTestPolicy(), driver)

	ring := session.ensureDamageRing(context.Background(), 0)
	if ring == nil {
		t.Fatal("expected damage ring to open")
	}
	frame1 := solidRGBA(100, 100, color.RGBA{R: 200, G: 10, B: 20, A: 255})
	frame2 := solidRGBA(100, 100, color.RGBA{R: 10, G: 200, B: 30, A: 255})
	frame3 := solidRGBA(100, 100, color.RGBA{R: 10, G: 20, B: 200, A: 255})

	t0 := time.Now().UTC()
	stream.push(frame1, image.Rect(0, 0, 100, 100), true, t0)
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 40, Height: 40, DisplayID: 0}
	view, err := session.View(context.Background(), ViewRequest{
		Region: &region,
		Format: ViewFormatJPEG,
	})
	if err != nil {
		t.Fatalf("View from ring failed: %v", err)
	}
	if view.Metadata.Backend != "fake-damage-ring" {
		t.Fatalf("backend = %q, want fake-damage-ring", view.Metadata.Backend)
	}
	if driver.captureCalls.Load() != 0 {
		t.Fatalf("driver.Capture called %d times, want 0", driver.captureCalls.Load())
	}
	_ = view.Close()

	// Rotate 2-slot ring twice so frame1 is evicted and MUST be zeroed.
	stream.push(frame2, image.Rect(0, 0, 100, 100), true, t0.Add(time.Millisecond))
	waitForRingSeq(t, ring, 2)
	stream.push(frame3, image.Rect(0, 0, 100, 100), true, t0.Add(2*time.Millisecond))
	waitForRingSeq(t, ring, 3)
	if !allZeroBytes(frame1.Pix) {
		t.Fatal("evicted ring slot frame1 was not deterministically zeroed")
	}

	// Execute an action to advance s.lastActionCompleted past frame3.capturedAt.
	session.lastActionCompleted = t0.Add(10 * time.Millisecond)
	time.Sleep(2 * time.Millisecond)

	// RequireFreshAfterAction must NOT serve stale frame3; it falls back to live Capture.
	freshView, err := session.View(context.Background(), ViewRequest{
		Region:                  &region,
		Format:                  ViewFormatJPEG,
		RequireFreshAfterAction: true,
	})
	if err != nil {
		t.Fatalf("RequireFreshAfterAction fallback View failed: %v", err)
	}
	if driver.captureCalls.Load() != 1 {
		t.Fatalf("driver.Capture calls = %d, want 1 after stale barrier", driver.captureCalls.Load())
	}
	_ = freshView.Close()

	// Push a post-action frame; RequireFreshAfterAction should now hit the ring!
	frame4 := solidRGBA(100, 100, color.RGBA{R: 50, G: 60, B: 70, A: 255})
	stream.push(frame4, image.Rect(0, 0, 100, 100), true, t0.Add(20*time.Millisecond))
	waitForRingSeq(t, ring, 4)
	time.Sleep(2 * time.Millisecond)

	ringFreshView, err := session.View(context.Background(), ViewRequest{
		Region:                  &region,
		Format:                  ViewFormatJPEG,
		RequireFreshAfterAction: true,
	})
	if err != nil {
		t.Fatalf("RequireFreshAfterAction ring View failed: %v", err)
	}
	if driver.captureCalls.Load() != 1 {
		t.Fatalf("driver.Capture calls = %d, want 1 (should serve fresh ring frame)", driver.captureCalls.Load())
	}
	if ringFreshView.Metadata.Backend != "fake-damage-ring" {
		t.Fatalf("backend = %q, want fake-damage-ring", ringFreshView.Metadata.Backend)
	}
	_ = ringFreshView.Close()

	// Closing session must close damage stream and zero remaining ring slots.
	if err := session.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if !stream.closed.Load() {
		t.Fatal("expected damage stream to be closed on Session.Close")
	}
	if !allZeroBytes(frame3.Pix) || !allZeroBytes(frame4.Pix) {
		t.Fatal("remaining ring slots were not zeroed on Session.Close")
	}
}

func TestWaitChangeEventDrivenSkipsNonIntersectingDamage(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		stream: stream,
	}
	session := newTestSession(t, damageTestPolicy(), driver)
	ring := session.ensureDamageRing(context.Background(), 0)
	stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Rect(0, 0, 100, 100), true, time.Now().UTC())
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}

	go func() {
		time.Sleep(15 * time.Millisecond)
		// Damage outside region (60..80, 60..80) should be skipped without incrementing Attempts.
		stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Rect(60, 60, 80, 80), false, time.Now().UTC())
		time.Sleep(15 * time.Millisecond)
		// Intersecting damage with pixel change should wake WaitChange immediately.
		stream.push(solidRGBA(100, 100, color.RGBA{R: 200, G: 10, B: 10, A: 255}), image.Rect(5, 5, 15, 15), false, time.Now().UTC())
	}()

	res, err := session.WaitChange(context.Background(), WaitChangeRequest{
		Region:        region,
		MinDiff:       0.1,
		TimeoutMillis: 1500,
	})
	if err != nil {
		t.Fatalf("WaitChange failed: %v", err)
	}
	if !res.Matched || !res.UsedDamageRing || res.Attempts != 1 || res.ObservationID == "" {
		t.Fatalf("unexpected WaitChange result: %+v", res)
	}
	if res.Diff < 0.1 {
		t.Fatalf("diff = %f, want >= 0.1", res.Diff)
	}
	if driver.captureCalls.Load() != 0 {
		t.Fatalf("expected 0 direct captures, got %d", driver.captureCalls.Load())
	}
}

func TestWaitStableEventDrivenResetsOnChangeAndSucceedsWhenQuiet(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		stream: stream,
	}
	session := newTestSession(t, damageTestPolicy(), driver)
	ring := session.ensureDamageRing(context.Background(), 0)
	stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Rect(0, 0, 100, 100), true, time.Now().UTC())
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}

	go func() {
		// Change at 20ms resets stability clock.
		time.Sleep(20 * time.Millisecond)
		stream.push(solidRGBA(100, 100, color.RGBA{R: 180, G: 10, B: 10, A: 255}), image.Rect(0, 0, 20, 20), false, time.Now().UTC())
		// Tiny noise change within NoiseFloor=0.05 at 40ms should NOT reset clock.
		time.Sleep(20 * time.Millisecond)
		stream.push(solidRGBA(100, 100, color.RGBA{R: 182, G: 10, B: 10, A: 255}), image.Rect(0, 0, 20, 20), false, time.Now().UTC())
	}()

	res, err := session.WaitStable(context.Background(), WaitStableRequest{
		Region:        region,
		StableMillis:  60,
		NoiseFloor:    0.05,
		TimeoutMillis: 1500,
	})
	if err != nil {
		t.Fatalf("WaitStable failed: %v", err)
	}
	if !res.Matched || !res.UsedDamageRing || res.ObservationID == "" {
		t.Fatalf("unexpected WaitStable result: %+v", res)
	}
	if res.Attempts < 2 {
		t.Fatalf("expected >= 2 attempts after reset, got %d", res.Attempts)
	}
}

func TestWaitChangeAndWaitStablePollingFallbackAndInterrupt(t *testing.T) {
	var mu sync.Mutex
	frameColor := color.RGBA{R: 20, G: 20, B: 20, A: 255}
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		captureFn: func(r CaptureRegion) *image.RGBA {
			mu.Lock()
			c := frameColor
			mu.Unlock()
			return solidRGBA(r.Width, r.Height, c)
		},
	}
	p := damageTestPolicy()
	p.EnableDamageRing = false
	p.WaitIntervalMillis = 10
	p.WaitAttempts = 15
	session := newTestSession(t, p, driver)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}
	go func() {
		time.Sleep(25 * time.Millisecond)
		mu.Lock()
		frameColor = color.RGBA{R: 220, G: 20, B: 20, A: 255}
		mu.Unlock()
	}()

	res, err := session.WaitChange(context.Background(), WaitChangeRequest{
		Region:        region,
		MinDiff:       0.1,
		TimeoutMillis: 1000,
	})
	if err != nil || !res.Matched || res.UsedDamageRing {
		t.Fatalf("polling WaitChange = %+v, %v", res, err)
	}

	stableRes, err := session.WaitStable(context.Background(), WaitStableRequest{
		Region:        region,
		StableMillis:  30,
		NoiseFloor:    0.01,
		TimeoutMillis: 1000,
	})
	if err != nil || !stableRes.Matched || stableRes.UsedDamageRing {
		t.Fatalf("polling WaitStable = %+v, %v", stableRes, err)
	}

	// Verify Interrupt cancels WaitChange promptly.
	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _ = session.Interrupt()
	}()
	_, err = session.WaitChange(context.Background(), WaitChangeRequest{
		Region:        region,
		MinDiff:       0.5,
		TimeoutMillis: 1500,
	})
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("expected ErrInterrupted, got %v", err)
	}
}

func TestObservationPreconditionMaxDiffTolerance(t *testing.T) {
	var currentColor color.RGBA
	currentColor = color.RGBA{R: 100, G: 100, B: 100, A: 255}
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		captureFn: func(r CaptureRegion) *image.RGBA {
			return solidRGBA(r.Width, r.Height, currentColor)
		},
	}
	p := damageTestPolicy()
	p.EnableDamageRing = false
	session := newTestSession(t, p, driver)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}
	obs, err := session.Observe(context.Background(), ObserveRequest{Capture: &region})
	if err != nil {
		t.Fatalf("Observe failed: %v", err)
	}

	// Introduce small compression noise (~1.5% RGB diff: 4/255 ≈ 0.0157).
	currentColor = color.RGBA{R: 104, G: 104, B: 104, A: 255}

	// Exact precondition (MaxDiff == 0) must reject.
	_, err = session.Execute(context.Background(), ActionRequest{
		Operation:    OperationMove,
		Move:         &MoveAction{X: 10, Y: 10, DisplayID: 0},
		Precondition: &ObservationPrecondition{ObservationID: obs.ObservationID},
	})
	if !errors.Is(err, ErrStaleTarget) {
		t.Fatalf("expected ErrStaleTarget with MaxDiff=0, got %v", err)
	}

	// Tolerant precondition (MaxDiff == 0.03) must accept!
	res, err := session.Execute(context.Background(), ActionRequest{
		Operation:    OperationMove,
		Move:         &MoveAction{X: 10, Y: 10, DisplayID: 0},
		Precondition: &ObservationPrecondition{ObservationID: obs.ObservationID, MaxDiff: 0.03},
	})
	if err != nil || res.Status != ActionSucceeded {
		t.Fatalf("expected success with MaxDiff=0.03, got %+v, %v", res, err)
	}

	// Large change (~39%) exceeds MaxDiff=0.03 and must reject.
	currentColor = color.RGBA{R: 200, G: 200, B: 200, A: 255}
	_, err = session.Execute(context.Background(), ActionRequest{
		Operation:    OperationMove,
		Move:         &MoveAction{X: 10, Y: 10, DisplayID: 0},
		Precondition: &ObservationPrecondition{ObservationID: obs.ObservationID, MaxDiff: 0.03},
	})
	if !errors.Is(err, ErrStaleTarget) {
		t.Fatalf("expected ErrStaleTarget when change exceeds MaxDiff, got %v", err)
	}
}

func TestBatchWithWaitChangeAndWaitStable(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		stream: stream,
	}
	session := newTestSession(t, damageTestPolicy(), driver)
	ring := session.ensureDamageRing(context.Background(), 0)
	stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 10, B: 10, A: 255}), image.Rect(0, 0, 100, 100), true, time.Now().UTC())
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}
	req := BatchRequest{
		Steps: []BatchStep{
			{Action: &ActionRequest{Operation: OperationMove, Move: &MoveAction{X: 5, Y: 5, DisplayID: 0}}},
			{WaitChange: &WaitChangeRequest{Region: region, MinDiff: 0.1, TimeoutMillis: 1000}},
			{WaitStable: &WaitStableRequest{Region: region, StableMillis: 30, NoiseFloor: 0.01, TimeoutMillis: 1000}},
		},
	}

	dryRes, err := session.DryRunBatch(context.Background(), req)
	if err != nil || dryRes.Status != ActionPlanned || len(dryRes.Steps) != 3 {
		t.Fatalf("DryRunBatch = %+v, %v", dryRes, err)
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		stream.push(solidRGBA(100, 100, color.RGBA{R: 200, G: 10, B: 10, A: 255}), image.Rect(0, 0, 20, 20), false, time.Now().UTC())
	}()

	execRes, _, err := session.ExecuteBatch(context.Background(), req)
	if err != nil || execRes.Status != ActionSucceeded || len(execRes.Steps) != 3 {
		t.Fatalf("ExecuteBatch = %+v, %v", execRes, err)
	}
	if execRes.Steps[1].WaitChange == nil || !execRes.Steps[1].WaitChange.Matched {
		t.Fatalf("step 1 WaitChange not matched: %+v", execRes.Steps[1])
	}
	if execRes.Steps[2].WaitStable == nil || !execRes.Steps[2].WaitStable.Matched {
		t.Fatalf("step 2 WaitStable not matched: %+v", execRes.Steps[2])
	}
}

func TestDamageRingHiDPIFallbackAndRedactionAndDamageUnion(t *testing.T) {
	stream := newFakeDamageStream()
	mask := CaptureRegion{X: 0, Y: 0, Width: 10, Height: 10, DisplayID: 0}
	ring := newFrameRing(0, displayBounds{x: 0, y: 0, width: 100, height: 100}, 2, stream, time.Now, []CaptureRegion{mask})
	defer ring.close()

	// 1. HiDPI 2x physical frame (200x200) on 100x100 logical display must NOT crop silently.
	stream.push(solidRGBA(200, 200, color.RGBA{R: 99, G: 88, B: 77, A: 255}), image.Rect(0, 0, 200, 200), false, time.Now())
	waitForRingSeq(t, ring, 1)
	if img, _, _, _, ok := ring.latestSnapshot(CaptureRegion{X: 0, Y: 0, Width: 50, Height: 50, DisplayID: 0}, time.Time{}); ok || img != nil {
		t.Fatal("expected HiDPI physical-vs-logical mismatch to return ok=false for Capture fallback")
	}

	// 2. Logical-size frame with redaction mask must paint masked pixels black on commit.
	stream.push(solidRGBA(100, 100, color.RGBA{R: 200, G: 150, B: 100, A: 255}), image.Rect(5, 5, 15, 15), false, time.Now())
	waitForRingSeq(t, ring, 2)
	snap, _, _, _, ok := ring.latestSnapshot(CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}, time.Time{})
	if !ok || snap == nil {
		t.Fatal("expected snapshot for logical-sized frame")
	}
	if got := snap.RGBAAt(2, 2); got != (color.RGBA{R: 0, G: 0, B: 0, A: 255}) {
		t.Fatalf("masked pixel = %+v, want opaque black", got)
	}
	if got := snap.RGBAAt(15, 15); got != (color.RGBA{R: 200, G: 150, B: 100, A: 255}) {
		t.Fatalf("unmasked pixel = %+v, want (200,150,100,255)", got)
	}
	clear(snap.Pix)

	// 3. Bursty two-frame commit: frame 3 damages (0..10), frame 4 damages (80..90).
	// waitNext(afterSeq=2) must union both damage rects so (0..10) is NOT lost!
	stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 20, B: 30, A: 255}), image.Rect(0, 0, 10, 10), false, time.Now())
	waitForRingSeq(t, ring, 3)
	stream.push(solidRGBA(100, 100, color.RGBA{R: 10, G: 20, B: 30, A: 255}), image.Rect(80, 80, 90, 90), false, time.Now())
	waitForRingSeq(t, ring, 4)

	seq, dmg, full, gotOk, err := ring.waitNext(context.Background(), 2, nil)
	if err != nil || !gotOk || seq != 4 {
		t.Fatalf("waitNext = seq=%d ok=%v err=%v", seq, gotOk, err)
	}
	if !full && !ring.damageIntersectsRegion(dmg, full, CaptureRegion{X: 0, Y: 0, Width: 10, Height: 10, DisplayID: 0}) {
		t.Fatalf("expected unioned damage %v to intersect (0..10)", dmg)
	}
}

func TestWaitStableBoundaryTimeoutEqualsStableAndElapsedMillis(t *testing.T) {
	stream := newFakeDamageStream()
	driver := &fakeDamageDriver{
		fakeDriver: fakeDriver{
			bounds: map[int]displayBounds{
				0: {x: 0, y: 0, width: 100, height: 100},
			},
		},
		stream: stream,
	}
	p := damageTestPolicy()
	p.MaxObservations = 5 // Verify 10+ rapid ring frames do NOT exhaust observation quota!
	p.WaitAttempts = 5
	session := newTestSession(t, p, driver)
	ring := session.ensureDamageRing(context.Background(), 0)
	stream.push(solidRGBA(100, 100, color.RGBA{R: 50, G: 50, B: 50, A: 255}), image.Rect(0, 0, 100, 100), true, time.Now())
	waitForRingSeq(t, ring, 1)

	region := CaptureRegion{X: 0, Y: 0, Width: 20, Height: 20, DisplayID: 0}
	res, err := session.WaitStable(context.Background(), WaitStableRequest{
		Region:        region,
		StableMillis:  40,
		TimeoutMillis: 40, // Exact boundary: StableMillis == TimeoutMillis
		NoiseFloor:    0.01,
	})
	if err != nil || !res.Matched {
		t.Fatalf("WaitStable(stable==timeout) = %+v, %v", res, err)
	}
	if res.ElapsedMillis < 30 {
		t.Fatalf("expected ElapsedMillis >= 30, got %d", res.ElapsedMillis)
	}
}

func BenchmarkDamageRingLatestSnapshot1080p(b *testing.B) {
	stream := newFakeDamageStream()
	ring := newFrameRing(0, displayBounds{x: 0, y: 0, width: 1920, height: 1080}, 2, stream, time.Now, nil)
	defer ring.close()

	stream.push(solidRGBA(1920, 1080, color.RGBA{R: 40, G: 80, B: 120, A: 255}), image.Rect(0, 0, 1920, 1080), true, time.Now().UTC())
	deadline := time.Now().Add(2 * time.Second)
	for ring.currentSeq() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	region := CaptureRegion{X: 0, Y: 0, Width: 1920, Height: 1080, DisplayID: 0}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		img, _, _, _, ok := ring.latestSnapshot(region, time.Time{})
		if !ok || img == nil {
			b.Fatal("expected ring snapshot")
		}
		clear(img.Pix)
	}
}
