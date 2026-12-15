package agent

import (
	"context"
	"errors"
	"image"
	"math"
	"time"
)

// WaitChangeRequest waits until pixels in Region change relative to either an
// explicit retained BaselineObservationID or an initial baseline capture.
type WaitChangeRequest struct {
	Region                CaptureRegion `json:"region"`
	BaselineObservationID string        `json:"baseline_observation_id,omitempty"`
	MinDiff               float64       `json:"min_diff,omitempty"`
	TimeoutMillis         int           `json:"timeout_ms,omitempty"`
	Confirmed             bool          `json:"confirmed,omitempty"`
}

// WaitStableRequest waits until pixels in Region remain within NoiseFloor for
// StableMillis consecutive milliseconds.
type WaitStableRequest struct {
	Region        CaptureRegion `json:"region"`
	StableMillis  int           `json:"stable_ms"`
	NoiseFloor    float64       `json:"noise_floor,omitempty"`
	TimeoutMillis int           `json:"timeout_ms,omitempty"`
	Confirmed     bool          `json:"confirmed,omitempty"`
}

// WaitVisualResult reports the privacy-reduced outcome of desktop.wait-change
// or desktop.wait-stable. When matched, ObservationID references the sole
// retained matching observation.
type WaitVisualResult struct {
	SchemaVersion  string          `json:"schema_version"`
	ConditionID    string          `json:"condition_id"`
	Operation      Operation       `json:"operation"`
	Status         ConditionStatus `json:"status"`
	Matched        bool            `json:"matched"`
	Attempts       uint32          `json:"attempts"`
	Diff           float64         `json:"diff"`
	ElapsedMillis  int64           `json:"elapsed_ms"`
	ObservationID  string          `json:"observation_id,omitempty"`
	UsedDamageRing bool            `json:"used_damage_ring,omitempty"`
}

func validateWaitChangeRequest(request WaitChangeRequest) error {
	if err := validateCaptureRegion(request.Region, maxAgentCapturePixels); err != nil {
		return err
	}
	if request.BaselineObservationID != "" && !validObservationID(request.BaselineObservationID) {
		return errors.New("wait-change baseline_observation_id must be a valid RobotGo observation ID")
	}
	if math.IsNaN(request.MinDiff) || math.IsInf(request.MinDiff, 0) || request.MinDiff < 0 || request.MinDiff > 1 {
		return errors.New("wait-change min_diff must be between 0 and 1")
	}
	if request.TimeoutMillis < 0 || request.TimeoutMillis > maxAgentWaitTimeoutMS {
		return errors.New("wait-change timeout_ms is out of bounds")
	}
	return nil
}

func validateWaitStableRequest(request WaitStableRequest) error {
	if err := validateCaptureRegion(request.Region, maxAgentCapturePixels); err != nil {
		return err
	}
	if request.StableMillis <= 0 || request.StableMillis > maxAgentWaitTimeoutMS {
		return errors.New("wait-stable stable_ms must be positive and within policy limits")
	}
	if math.IsNaN(request.NoiseFloor) || math.IsInf(request.NoiseFloor, 0) || request.NoiseFloor < 0 || request.NoiseFloor > 1 {
		return errors.New("wait-stable noise_floor must be between 0 and 1")
	}
	if request.TimeoutMillis < 0 || request.TimeoutMillis > maxAgentWaitTimeoutMS {
		return errors.New("wait-stable timeout_ms is out of bounds")
	}
	if request.TimeoutMillis > 0 && request.TimeoutMillis < request.StableMillis {
		return errors.New("wait-stable timeout_ms must be at least stable_ms")
	}
	return nil
}

// rgbaDiffFraction computes the normalized mean absolute RGB channel
// difference in [0, 1] between two equally-sized RGBA images without
// allocating. Returns 1.0 if dimensions mismatch.
func rgbaDiffFraction(a, b *image.RGBA) float64 {
	if a == nil || b == nil {
		return 1
	}
	ab, bb := a.Bounds(), b.Bounds()
	w, h := ab.Dx(), ab.Dy()
	if w <= 0 || h <= 0 || w != bb.Dx() || h != bb.Dy() {
		return 1
	}
	var totalDiff uint64
	for y := 0; y < h; y++ {
		aRow := a.Pix[y*a.Stride : y*a.Stride+w*4]
		bRow := b.Pix[y*b.Stride : y*b.Stride+w*4]
		for x := 0; x < len(aRow); x += 4 {
			totalDiff += absDiffU8(aRow[x], bRow[x]) +
				absDiffU8(aRow[x+1], bRow[x+1]) +
				absDiffU8(aRow[x+2], bRow[x+2])
		}
	}
	maxTotal := float64(uint64(w) * uint64(h) * 3 * 255)
	if maxTotal <= 0 {
		return 0
	}
	return float64(totalDiff) / maxTotal
}

func changeThresholdMet(diff, minDiff float64) bool {
	if minDiff <= 0 {
		return diff > 0
	}
	return diff >= minDiff
}

// WaitChange waits until pixels in request.Region change relative to a
// baseline observation or initial frame. When EnableDamageRing is active,
// wakeups are event-driven via Wayland copy_with_damage; otherwise bounded
// polling is used. Discarded frames are deterministically zeroed.
func (s *Session) WaitChange(ctx context.Context, request WaitChangeRequest) (WaitVisualResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := WaitVisualResult{
		SchemaVersion: ConditionSchemaVersion,
		ConditionID:   newConditionID(),
		Operation:     OperationWaitChange,
		Status:        ConditionNotMatched,
	}
	if err := validateWaitChangeRequest(request); err != nil {
		return result, conditionError(ErrorInvalidInput, OperationWaitChange, "invalid change-wait request", err)
	}
	if err := s.acquire(ctx); err != nil {
		return result, conditionOperationError(OperationWaitChange, err)
	}
	defer s.release()
	startGen, interruptCh := s.currentInterruptState()
	return s.waitChangeWithActionGateHeld(ctx, request, result, startGen, interruptCh)
}

func (s *Session) effectiveWaitTimeout(requestedMillis int) time.Duration {
	limit := s.policy.WaitTimeoutMillis
	if requestedMillis > 0 && requestedMillis < limit {
		limit = requestedMillis
	}
	return time.Duration(limit) * time.Millisecond
}

func (s *Session) beginVisualWait(ctx context.Context, op Operation, region CaptureRegion, confirmed bool, conditionID string) error {
	if err := ctx.Err(); err != nil {
		return conditionOperationError(op, observationContextError(ctx))
	}
	if err := s.ensureOpen(); err != nil {
		return conditionOperationError(op, err)
	}
	if err := s.authorizeCondition(op, confirmed); err != nil {
		return err
	}
	if _, allowed := s.policy.allowDisplay[region.DisplayID]; !allowed {
		return conditionError(ErrorPolicyDenied, op, "agent policy denied the wait display", ErrPolicyDenied)
	}
	if err := validateCaptureRegion(region, s.policy.MaxCapturePixels); err != nil {
		return conditionError(ErrorPolicyDenied, op, "agent policy denied the wait capture size", ErrPolicyDenied)
	}
	s.quotaMu.Lock()
	if s.usedQueries >= s.policy.MaxQueries {
		s.quotaMu.Unlock()
		return conditionError(ErrorPolicyDenied, op, "agent policy query limit reached", ErrPolicyDenied)
	}
	if s.usedObservations >= s.policy.MaxObservations {
		s.quotaMu.Unlock()
		return conditionError(ErrorPolicyDenied, op, "agent policy observation limit reached", ErrPolicyDenied)
	}
	s.usedQueries++
	s.quotaMu.Unlock()
	if err := s.emitConditionAudit(ctx, AuditConditionStarted, op, conditionID, "", "", 0, ""); err != nil {
		s.quotaMu.Lock()
		s.usedQueries--
		s.quotaMu.Unlock()
		return conditionError(ErrorAuditDelivery, op, "audit sink rejected visual-wait intent", err)
	}
	return nil
}

func (s *Session) captureRegionForVisualWait(ctx context.Context, region CaptureRegion, ring *frameRing) (*capturedFrame, uint64, bool, error) {
	if ring != nil {
		if img, seq, _, _, ok := ring.latestSnapshot(region, time.Time{}); ok {
			ringBounds := ring.bounds
			frame, err := s.captureWithResolvedBounds(
				ctx,
				region,
				s.policy.MaxCapturePixels,
				true,
				func(context.Context, CaptureRegion) (image.Image, error) {
					return wrapOwnedCapture(img), nil
				},
				&ringBounds,
			)
			if err != nil {
				return nil, 0, false, err
			}
			return frame, seq, true, nil
		}
	}
	frame, err := s.capture(ctx, region, true)
	if err != nil {
		return nil, 0, false, err
	}
	return frame, ring.currentSeq(), false, nil
}

func (s *Session) commitVisualWaitMatch(
	ctx context.Context,
	waitCtx context.Context,
	op Operation,
	frame *capturedFrame,
	result *WaitVisualResult,
) (WaitVisualResult, error) {
	diagnostics, diagnosticsErr := s.runtimeDiagnostics(waitCtx)
	if diagnosticsErr != nil {
		_ = frame.buffer.close()
		diagnosticsErr = s.normalizeConditionError(op, diagnosticsErr)
		return *result, s.finishConditionFailure(ctx, op, result.ConditionID, "", result.Status, result.Attempts, diagnosticsErr)
	}
	observation := observationFromFrame(frame, diagnostics, OperationObserve)
	s.storeObservation(observation)
	result.Status = ConditionMatched
	result.Matched = true
	result.ObservationID = observation.ObservationID
	if auditErr := s.emitConditionAudit(ctx, AuditConditionFinished, op, result.ConditionID, observation.ObservationID, result.Status, result.Attempts, ""); auditErr != nil {
		return *result, conditionError(ErrorAuditDelivery, op, "visual wait completed but audit delivery failed", auditErr)
	}
	return *result, nil
}

func (s *Session) waitChangeWithActionGateHeld(
	ctx context.Context,
	request WaitChangeRequest,
	result WaitVisualResult,
	startGen uint64,
	interruptCh <-chan struct{},
) (WaitVisualResult, error) {
	started := s.now()
	defer func() {
		result.ElapsedMillis = max(int64(0), s.now().Sub(started).Milliseconds())
	}()

	if err := s.checkInterrupted(startGen); err != nil {
		return result, conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
	}
	if err := s.beginVisualWait(ctx, OperationWaitChange, request.Region, request.Confirmed, result.ConditionID); err != nil {
		return result, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, s.effectiveWaitTimeout(request.TimeoutMillis))
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()

	ring := s.ensureDamageRing(waitCtx, request.Region.DisplayID)
	result.UsedDamageRing = ring != nil

	var (
		baseline *image.RGBA
		lastSeq  uint64
	)
	defer func() {
		if baseline != nil {
			clear(baseline.Pix)
			baseline = nil
		}
	}()

	if request.BaselineObservationID != "" {
		rec, ok := s.observation(request.BaselineObservationID)
		if !ok || !rec.hasCapture || rec.region != request.Region {
			err := conditionError(ErrorStaleTarget, OperationWaitChange, "baseline observation is unavailable or mismatched", ErrStaleTarget)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, 0, err)
		}
		img, err := rec.capture.image()
		if err != nil {
			err = conditionError(ErrorStaleTarget, OperationWaitChange, "baseline observation is closed", ErrStaleTarget)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, 0, err)
		}
		baseline = img
		lastSeq = 0
	} else {
		baseFrame, seq, _, err := s.captureRegionForVisualWait(waitCtx, request.Region, ring)
		if err != nil {
			err = s.normalizeConditionError(OperationWaitChange, err)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, 0, err)
		}
		img, imgErr := baseFrame.buffer.image()
		_ = baseFrame.buffer.close()
		if imgErr != nil {
			imgErr = s.normalizeConditionError(OperationWaitChange, imgErr)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, 0, imgErr)
		}
		baseline = img
		lastSeq = seq
	}

	if ring != nil {
		// If an explicit baseline was supplied and the ring already holds a
		// newer frame, test it immediately before blocking for damage.
		if request.BaselineObservationID != "" {
			if frame, seq, fromRing, err := s.captureRegionForVisualWait(waitCtx, request.Region, ring); err == nil && fromRing {
				result.Attempts++
				lastSeq = seq
				diff := rgbaDiffFraction(baseline, frame.buffer.pixels)
				result.Diff = diff
				if changeThresholdMet(diff, request.MinDiff) {
					return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitChange, frame, &result)
				}
				_ = frame.buffer.close()
			} else if frame != nil {
				_ = frame.buffer.close()
			}
		}

		for {
			if err := s.checkInterrupted(startGen); err != nil {
				err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
				return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			nextSeq, damage, fullFrame, ok, err := ring.waitNext(waitCtx, lastSeq, interruptCh)
			if err != nil {
				if errors.Is(err, ErrInterrupted) {
					err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
					return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				if errors.Is(err, context.DeadlineExceeded) {
					err = conditionError(ErrorConditionNotMet, OperationWaitChange, "region did not change before deadline", ErrConditionNotMet)
					return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				err = s.normalizeConditionError(OperationWaitChange, err)
				return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			if !ok {
				break
			}
			lastSeq = nextSeq
			if !ring.damageIntersectsRegion(damage, fullFrame, request.Region) {
				continue
			}
			frame, _, _, capErr := s.captureRegionForVisualWait(waitCtx, request.Region, ring)
			if capErr != nil {
				capErr = s.normalizeConditionError(OperationWaitChange, capErr)
				return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, capErr)
			}
			result.Attempts++
			diff := rgbaDiffFraction(baseline, frame.buffer.pixels)
			result.Diff = diff
			if changeThresholdMet(diff, request.MinDiff) {
				return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitChange, frame, &result)
			}
			_ = frame.buffer.close()
		}
	}

	// Bounded polling fallback when damage ring is unavailable or closed.
	for attempt := uint32(1); attempt <= s.policy.WaitAttempts; attempt++ {
		if err := s.checkInterrupted(startGen); err != nil {
			err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
		}
		if attempt > 1 || request.BaselineObservationID == "" {
			if err := s.waitInterruptible(waitCtx, time.Duration(s.policy.WaitIntervalMillis)*time.Millisecond, startGen, interruptCh); err != nil {
				if errors.Is(err, ErrInterrupted) {
					err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
					return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				if errors.Is(err, context.DeadlineExceeded) {
					err = conditionError(ErrorConditionNotMet, OperationWaitChange, "region did not change before deadline", ErrConditionNotMet)
					return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				err = s.normalizeConditionError(OperationWaitChange, err)
				return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
			}
		}
		frame, err := s.capture(waitCtx, request.Region, true)
		if err != nil {
			err = s.normalizeConditionError(OperationWaitChange, err)
			return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
		}
		result.Attempts++
		diff := rgbaDiffFraction(baseline, frame.buffer.pixels)
		result.Diff = diff
		if changeThresholdMet(diff, request.MinDiff) {
			return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitChange, frame, &result)
		}
		_ = frame.buffer.close()
	}

	err := conditionError(ErrorConditionNotMet, OperationWaitChange, "region did not change within bounded attempts", ErrConditionNotMet)
	return result, s.finishConditionFailure(ctx, OperationWaitChange, result.ConditionID, "", result.Status, result.Attempts, err)
}

// WaitStable waits until pixels in request.Region remain within
// request.NoiseFloor for request.StableMillis consecutive milliseconds.
func (s *Session) WaitStable(ctx context.Context, request WaitStableRequest) (WaitVisualResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := WaitVisualResult{
		SchemaVersion: ConditionSchemaVersion,
		ConditionID:   newConditionID(),
		Operation:     OperationWaitStable,
		Status:        ConditionNotMatched,
	}
	if err := validateWaitStableRequest(request); err != nil {
		return result, conditionError(ErrorInvalidInput, OperationWaitStable, "invalid stability-wait request", err)
	}
	if err := s.acquire(ctx); err != nil {
		return result, conditionOperationError(OperationWaitStable, err)
	}
	defer s.release()
	startGen, interruptCh := s.currentInterruptState()
	return s.waitStableWithActionGateHeld(ctx, request, result, startGen, interruptCh)
}

func (s *Session) waitStableWithActionGateHeld(
	ctx context.Context,
	request WaitStableRequest,
	result WaitVisualResult,
	startGen uint64,
	interruptCh <-chan struct{},
) (WaitVisualResult, error) {
	started := s.now()
	defer func() {
		result.ElapsedMillis = max(int64(0), s.now().Sub(started).Milliseconds())
	}()

	if err := s.checkInterrupted(startGen); err != nil {
		return result, conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
	}
	if err := s.beginVisualWait(ctx, OperationWaitStable, request.Region, request.Confirmed, result.ConditionID); err != nil {
		return result, err
	}
	timeout := s.effectiveWaitTimeout(request.TimeoutMillis)
	stableDur := time.Duration(request.StableMillis) * time.Millisecond
	if stableDur > timeout {
		err := conditionError(ErrorPolicyDenied, OperationWaitStable, "stable_ms exceeds wait timeout policy", ErrPolicyDenied)
		return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, 0, err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()

	ring := s.ensureDamageRing(waitCtx, request.Region.DisplayID)
	result.UsedDamageRing = ring != nil

	refFrame, lastSeq, _, err := s.captureRegionForVisualWait(waitCtx, request.Region, ring)
	if err != nil {
		err = s.normalizeConditionError(OperationWaitStable, err)
		return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, 0, err)
	}
	refOwned := true
	defer func() {
		if refOwned && refFrame != nil {
			_ = refFrame.buffer.close()
		}
	}()
	result.Attempts = 1
	stableSince := s.now()

	if ring != nil {
		for {
			if err := s.checkInterrupted(startGen); err != nil {
				err = conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
				return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			elapsed := s.now().Sub(stableSince)
			if elapsed >= stableDur {
				refOwned = false
				return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitStable, refFrame, &result)
			}
			remaining := stableDur - elapsed
			stepCtx, stepCancel := context.WithTimeout(waitCtx, remaining)
			nextSeq, damage, fullFrame, ok, waitErr := ring.waitNext(stepCtx, lastSeq, interruptCh)
			stepCancel()

			if waitErr != nil {
				if errors.Is(waitErr, ErrInterrupted) {
					err := conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", waitErr)
					return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				// If our step stability timer expired while overall waitCtx is
				// still live, no qualifying change occurred for StableMillis!
				if errors.Is(waitErr, context.DeadlineExceeded) && waitCtx.Err() == nil {
					refOwned = false
					return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitStable, refFrame, &result)
				}
				if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
					err := conditionError(ErrorConditionNotMet, OperationWaitStable, "region did not stabilize before deadline", ErrConditionNotMet)
					return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
				}
				err := s.normalizeConditionError(OperationWaitStable, waitErr)
				return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			if !ok {
				break
			}
			lastSeq = nextSeq
			if !ring.damageIntersectsRegion(damage, fullFrame, request.Region) {
				continue
			}
			nextFrame, _, _, capErr := s.captureRegionForVisualWait(waitCtx, request.Region, ring)
			if capErr != nil {
				capErr = s.normalizeConditionError(OperationWaitStable, capErr)
				return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, capErr)
			}
			result.Attempts++
			diff := rgbaDiffFraction(refFrame.buffer.pixels, nextFrame.buffer.pixels)
			result.Diff = diff
			if diff > request.NoiseFloor {
				_ = refFrame.buffer.close()
				refFrame = nextFrame
				stableSince = s.now()
			} else {
				_ = nextFrame.buffer.close()
			}
		}
	}

	// Polling fallback when damage ring is unavailable or closed.
	pollInterval := time.Duration(s.policy.WaitIntervalMillis) * time.Millisecond
	if pollInterval <= 0 || pollInterval > stableDur {
		pollInterval = max(time.Millisecond, stableDur/2)
	}
	for attempt := uint32(1); attempt < s.policy.WaitAttempts; attempt++ {
		if err := s.checkInterrupted(startGen); err != nil {
			err = conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
			return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
		}
		elapsed := s.now().Sub(stableSince)
		if elapsed >= stableDur {
			refOwned = false
			return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitStable, refFrame, &result)
		}
		sleepDur := min(pollInterval, stableDur-elapsed)
		if err := s.waitInterruptible(waitCtx, sleepDur, startGen, interruptCh); err != nil {
			if errors.Is(err, ErrInterrupted) {
				err = conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
				return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			if errors.Is(err, context.DeadlineExceeded) {
				err = conditionError(ErrorConditionNotMet, OperationWaitStable, "region did not stabilize before deadline", ErrConditionNotMet)
				return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
			}
			err = s.normalizeConditionError(OperationWaitStable, err)
			return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
		}
		nextFrame, capErr := s.capture(waitCtx, request.Region, true)
		if capErr != nil {
			capErr = s.normalizeConditionError(OperationWaitStable, capErr)
			return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, capErr)
		}
		result.Attempts++
		diff := rgbaDiffFraction(refFrame.buffer.pixels, nextFrame.buffer.pixels)
		result.Diff = diff
		if diff > request.NoiseFloor {
			_ = refFrame.buffer.close()
			refFrame = nextFrame
			stableSince = s.now()
		} else {
			_ = nextFrame.buffer.close()
			if s.now().Sub(stableSince) >= stableDur {
				refOwned = false
				return s.commitVisualWaitMatch(ctx, waitCtx, OperationWaitStable, refFrame, &result)
			}
		}
	}

	err = conditionError(ErrorConditionNotMet, OperationWaitStable, "region did not stabilize within bounded attempts", ErrConditionNotMet)
	return result, s.finishConditionFailure(ctx, OperationWaitStable, result.ConditionID, "", result.Status, result.Attempts, err)
}
