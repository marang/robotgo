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

// snapshotRegionForVisualWait reads an in-memory RGBA snapshot from the damage
// ring without charging observation quota or computing SHA-256 on discarded
// intermediate frames. If the ring has no matching snapshot, it falls back to
// a direct quota-bearing driver capture.
func (s *Session) snapshotRegionForVisualWait(ctx context.Context, region CaptureRegion, ring *frameRing) (*image.RGBA, uint64, bool, error) {
	if ring != nil {
		if img, seq, _, _, ok := ring.latestSnapshot(region, time.Time{}); ok {
			return img, seq, true, nil
		}
	}
	frame, err := s.capture(ctx, region, true)
	if err != nil {
		return nil, 0, false, err
	}
	img, imgErr := frame.buffer.image()
	_ = frame.buffer.close()
	if imgErr != nil {
		return nil, 0, false, imgErr
	}
	return img, ring.currentSeq(), false, nil
}

// commitVisualWaitMatchImage wraps a matched RGBA image (taking ownership so
// callers must not wipe it after calling), charges observation quota once for
// ring-sourced matches, stores the retained observation, and emits audit.
func (s *Session) commitVisualWaitMatchImage(
	ctx context.Context,
	op Operation,
	region CaptureRegion,
	matchedImg *image.RGBA,
	ring *frameRing,
	fromRing bool,
	result *WaitVisualResult,
) (WaitVisualResult, error) {
	var (
		frame *capturedFrame
		err   error
	)
	if fromRing && ring != nil {
		ringBounds := ring.bounds
		frame, err = s.captureWithResolvedBounds(
			ctx,
			region,
			s.policy.MaxCapturePixels,
			true,
			func(context.Context, CaptureRegion) (image.Image, error) {
				return wrapOwnedCapture(matchedImg), nil
			},
			&ringBounds,
		)
	} else {
		// Direct capture already charged observation quota when fetched;
		// adopt the owned RGBA buffer without double-charging.
		frame, _, err = newCaptureObservationWithOwnership(region, wrapOwnedCapture(matchedImg), s.policy.MaxCapturePixels)
		if err != nil {
			clear(matchedImg.Pix)
		}
	}
	if err != nil {
		err = s.normalizeConditionError(op, err)
		return *result, s.finishConditionFailure(ctx, op, result.ConditionID, "", result.Status, result.Attempts, err)
	}
	diagnostics, diagnosticsErr := s.runtimeDiagnostics(ctx)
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

func (s *Session) classifyVisualWaitError(callerCtx context.Context, op Operation, err error, deadlineMsg string) error {
	if s.ctx.Err() != nil {
		return s.normalizeConditionError(op, err)
	}
	if callerCtx.Err() != nil {
		return conditionOperationError(op, observationContextError(callerCtx))
	}
	if errors.Is(err, ErrInterrupted) {
		return conditionError(ErrorInterrupted, op, "agent operation interrupted", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return conditionError(ErrorConditionNotMet, op, deadlineMsg, ErrConditionNotMet)
	}
	return s.normalizeConditionError(op, err)
}

func (s *Session) waitChangeWithActionGateHeld(
	ctx context.Context,
	request WaitChangeRequest,
	initial WaitVisualResult,
	startGen uint64,
	interruptCh <-chan struct{},
) (out WaitVisualResult, retErr error) {
	out = initial
	started := s.now()
	defer func() {
		out.ElapsedMillis = max(int64(0), s.now().Sub(started).Milliseconds())
	}()

	if s.ctx.Err() != nil {
		return out, conditionOperationError(OperationWaitChange, s.ensureOpen())
	}
	if err := s.checkInterrupted(startGen); err != nil {
		return out, conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
	}
	if err := s.beginVisualWait(ctx, OperationWaitChange, request.Region, request.Confirmed, out.ConditionID); err != nil {
		return out, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, s.effectiveWaitTimeout(request.TimeoutMillis))
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()

	ring := s.ensureDamageRing(waitCtx, request.Region.DisplayID)
	out.UsedDamageRing = ring != nil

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
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, 0, err)
		}
		img, err := rec.capture.image()
		if err != nil {
			err = conditionError(ErrorStaleTarget, OperationWaitChange, "baseline observation is closed", ErrStaleTarget)
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, 0, err)
		}
		baseline = img
		lastSeq = 0
	} else {
		baseImg, seq, _, err := s.snapshotRegionForVisualWait(waitCtx, request.Region, ring)
		if err != nil {
			err = s.normalizeConditionError(OperationWaitChange, err)
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, 0, err)
		}
		baseline = baseImg
		lastSeq = seq
	}

	if ring != nil {
		// If an explicit baseline was supplied and the ring already holds a
		// frame, test it immediately before blocking for damage.
		if request.BaselineObservationID != "" {
			if img, seq, _, _, ok := ring.latestSnapshot(request.Region, time.Time{}); ok {
				out.Attempts++
				lastSeq = seq
				diff := rgbaDiffFraction(baseline, img)
				out.Diff = diff
				if changeThresholdMet(diff, request.MinDiff) {
					return s.commitVisualWaitMatchImage(ctx, OperationWaitChange, request.Region, img, ring, true, &out)
				}
				clear(img.Pix)
			}
		}

		for {
			if s.ctx.Err() != nil {
				err := s.normalizeConditionError(OperationWaitChange, ErrSessionClosed)
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			if err := s.checkInterrupted(startGen); err != nil {
				err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			nextSeq, damage, fullFrame, ok, err := ring.waitNext(waitCtx, lastSeq, interruptCh)
			if err != nil {
				err = s.classifyVisualWaitError(ctx, OperationWaitChange, err, "region did not change before deadline")
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			if !ok {
				break
			}
			lastSeq = nextSeq
			if !ring.damageIntersectsRegion(damage, fullFrame, request.Region) {
				continue
			}
			img, _, fromRing, capErr := s.snapshotRegionForVisualWait(waitCtx, request.Region, ring)
			if capErr != nil {
				capErr = s.normalizeConditionError(OperationWaitChange, capErr)
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, capErr)
			}
			out.Attempts++
			diff := rgbaDiffFraction(baseline, img)
			out.Diff = diff
			if changeThresholdMet(diff, request.MinDiff) {
				return s.commitVisualWaitMatchImage(ctx, OperationWaitChange, request.Region, img, ring, fromRing, &out)
			}
			clear(img.Pix)
		}
	}

	// Bounded polling fallback when damage ring is unavailable or closed.
	for attempt := uint32(1); attempt <= s.policy.WaitAttempts; attempt++ {
		if s.ctx.Err() != nil {
			err := s.normalizeConditionError(OperationWaitChange, ErrSessionClosed)
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
		}
		if err := s.checkInterrupted(startGen); err != nil {
			err = conditionError(ErrorInterrupted, OperationWaitChange, "agent operation interrupted", err)
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
		}
		if attempt > 1 || request.BaselineObservationID == "" {
			if err := s.waitInterruptible(waitCtx, time.Duration(s.policy.WaitIntervalMillis)*time.Millisecond, startGen, interruptCh); err != nil {
				err = s.classifyVisualWaitError(ctx, OperationWaitChange, err, "region did not change before deadline")
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
			}
		}
		frame, err := s.capture(waitCtx, request.Region, true)
		if err != nil {
			err = s.normalizeConditionError(OperationWaitChange, err)
			return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
		}
		out.Attempts++
		diff := rgbaDiffFraction(baseline, frame.buffer.pixels)
		out.Diff = diff
		if changeThresholdMet(diff, request.MinDiff) {
			diagnostics, diagnosticsErr := s.runtimeDiagnostics(ctx)
			if diagnosticsErr != nil {
				_ = frame.buffer.close()
				diagnosticsErr = s.normalizeConditionError(OperationWaitChange, diagnosticsErr)
				return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, diagnosticsErr)
			}
			observation := observationFromFrame(frame, diagnostics, OperationObserve)
			s.storeObservation(observation)
			out.Status = ConditionMatched
			out.Matched = true
			out.ObservationID = observation.ObservationID
			if auditErr := s.emitConditionAudit(ctx, AuditConditionFinished, OperationWaitChange, out.ConditionID, observation.ObservationID, out.Status, out.Attempts, ""); auditErr != nil {
				return out, conditionError(ErrorAuditDelivery, OperationWaitChange, "visual wait completed but audit delivery failed", auditErr)
			}
			return out, nil
		}
		_ = frame.buffer.close()
	}

	err := conditionError(ErrorConditionNotMet, OperationWaitChange, "region did not change within bounded attempts", ErrConditionNotMet)
	return out, s.finishConditionFailure(ctx, OperationWaitChange, out.ConditionID, "", out.Status, out.Attempts, err)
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
	initial WaitVisualResult,
	startGen uint64,
	interruptCh <-chan struct{},
) (out WaitVisualResult, retErr error) {
	out = initial
	started := s.now()
	defer func() {
		out.ElapsedMillis = max(int64(0), s.now().Sub(started).Milliseconds())
	}()

	if s.ctx.Err() != nil {
		return out, conditionOperationError(OperationWaitStable, s.ensureOpen())
	}
	if err := s.checkInterrupted(startGen); err != nil {
		return out, conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
	}
	if err := s.beginVisualWait(ctx, OperationWaitStable, request.Region, request.Confirmed, out.ConditionID); err != nil {
		return out, err
	}
	timeout := s.effectiveWaitTimeout(request.TimeoutMillis)
	stableDur := time.Duration(request.StableMillis) * time.Millisecond
	if stableDur > timeout {
		err := conditionError(ErrorPolicyDenied, OperationWaitStable, "stable_ms exceeds wait timeout policy", ErrPolicyDenied)
		return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, 0, err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	stopSessionCancel := context.AfterFunc(s.ctx, cancel)
	defer func() {
		stopSessionCancel()
		cancel()
	}()

	ring := s.ensureDamageRing(waitCtx, request.Region.DisplayID)
	out.UsedDamageRing = ring != nil

	refImg, lastSeq, refFromRing, err := s.snapshotRegionForVisualWait(waitCtx, request.Region, ring)
	if err != nil {
		err = s.normalizeConditionError(OperationWaitStable, err)
		return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, 0, err)
	}
	refOwned := true
	defer func() {
		if refOwned && refImg != nil {
			clear(refImg.Pix)
			refImg = nil
		}
	}()
	out.Attempts = 1
	stableSince := s.now()

	if ring != nil {
		for {
			if s.ctx.Err() != nil {
				err := s.normalizeConditionError(OperationWaitStable, ErrSessionClosed)
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			if err := s.checkInterrupted(startGen); err != nil {
				err = conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			elapsed := s.now().Sub(stableSince)
			if elapsed >= stableDur {
				refOwned = false
				return s.commitVisualWaitMatchImage(ctx, OperationWaitStable, request.Region, refImg, ring, refFromRing, &out)
			}
			remaining := stableDur - elapsed
			stepCtx, stepCancel := context.WithTimeout(waitCtx, remaining)
			nextSeq, damage, fullFrame, ok, waitErr := ring.waitNext(stepCtx, lastSeq, interruptCh)
			stepCancel()

			if waitErr != nil {
				if s.ctx.Err() != nil {
					err := s.normalizeConditionError(OperationWaitStable, waitErr)
					return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
				}
				if errors.Is(waitErr, ErrInterrupted) {
					err := conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", waitErr)
					return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
				}
				// If the stability duration elapsed (including the boundary
				// case where StableMillis == TimeoutMillis) and caller ctx is
				// still open, the region was stable for the full StableMillis.
				if errors.Is(waitErr, context.DeadlineExceeded) && ctx.Err() == nil &&
					(waitCtx.Err() == nil || s.now().Sub(stableSince) >= stableDur) {
					refOwned = false
					return s.commitVisualWaitMatchImage(ctx, OperationWaitStable, request.Region, refImg, ring, refFromRing, &out)
				}
				err := s.classifyVisualWaitError(ctx, OperationWaitStable, waitErr, "region did not stabilize before deadline")
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
			}
			if !ok {
				break
			}
			lastSeq = nextSeq
			if !ring.damageIntersectsRegion(damage, fullFrame, request.Region) {
				continue
			}
			nextImg, _, nextFromRing, capErr := s.snapshotRegionForVisualWait(waitCtx, request.Region, ring)
			if capErr != nil {
				capErr = s.normalizeConditionError(OperationWaitStable, capErr)
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, capErr)
			}
			out.Attempts++
			diff := rgbaDiffFraction(refImg, nextImg)
			out.Diff = diff
			if diff > request.NoiseFloor {
				clear(refImg.Pix)
				refImg = nextImg
				refFromRing = nextFromRing
				stableSince = s.now()
			} else {
				clear(nextImg.Pix)
			}
		}
	}

	// Polling fallback when damage ring is unavailable or closed.
	pollInterval := time.Duration(s.policy.WaitIntervalMillis) * time.Millisecond
	if pollInterval <= 0 || pollInterval > stableDur {
		pollInterval = max(time.Millisecond, stableDur/2)
	}
	for attempt := uint32(1); attempt <= s.policy.WaitAttempts; attempt++ {
		if s.ctx.Err() != nil {
			err := s.normalizeConditionError(OperationWaitStable, ErrSessionClosed)
			return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
		}
		if err := s.checkInterrupted(startGen); err != nil {
			err = conditionError(ErrorInterrupted, OperationWaitStable, "agent operation interrupted", err)
			return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
		}
		elapsed := s.now().Sub(stableSince)
		if elapsed >= stableDur {
			refOwned = false
			return s.commitVisualWaitMatchImage(ctx, OperationWaitStable, request.Region, refImg, ring, refFromRing, &out)
		}
		sleepDur := min(pollInterval, stableDur-elapsed)
		if err := s.waitInterruptible(waitCtx, sleepDur, startGen, interruptCh); err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && s.ctx.Err() == nil &&
				s.now().Sub(stableSince) >= stableDur {
				// Boundary case StableMillis == TimeoutMillis: perform one final
				// capture under caller ctx to confirm pixels stayed unchanged.
			} else {
				err = s.classifyVisualWaitError(ctx, OperationWaitStable, err, "region did not stabilize before deadline")
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
			}
		}
		captureCtx := waitCtx
		if waitCtx.Err() != nil && ctx.Err() == nil && s.ctx.Err() == nil && s.now().Sub(stableSince) >= stableDur {
			captureCtx = ctx
		}
		nextFrame, capErr := s.capture(captureCtx, request.Region, true)
		if capErr != nil {
			capErr = s.normalizeConditionError(OperationWaitStable, capErr)
			return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, capErr)
		}
		out.Attempts++
		diff := rgbaDiffFraction(refImg, nextFrame.buffer.pixels)
		out.Diff = diff
		if diff > request.NoiseFloor {
			nextImg, imgErr := nextFrame.buffer.image()
			_ = nextFrame.buffer.close()
			if imgErr != nil {
				imgErr = s.normalizeConditionError(OperationWaitStable, imgErr)
				return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, imgErr)
			}
			clear(refImg.Pix)
			refImg = nextImg
			refFromRing = false
			stableSince = s.now()
		} else {
			if s.now().Sub(stableSince) >= stableDur {
				diagnostics, diagnosticsErr := s.runtimeDiagnostics(ctx)
				if diagnosticsErr != nil {
					_ = nextFrame.buffer.close()
					diagnosticsErr = s.normalizeConditionError(OperationWaitStable, diagnosticsErr)
					return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, diagnosticsErr)
				}
				observation := observationFromFrame(nextFrame, diagnostics, OperationObserve)
				s.storeObservation(observation)
				out.Status = ConditionMatched
				out.Matched = true
				out.ObservationID = observation.ObservationID
				if auditErr := s.emitConditionAudit(ctx, AuditConditionFinished, OperationWaitStable, out.ConditionID, observation.ObservationID, out.Status, out.Attempts, ""); auditErr != nil {
					return out, conditionError(ErrorAuditDelivery, OperationWaitStable, "visual wait completed but audit delivery failed", auditErr)
				}
				return out, nil
			}
			_ = nextFrame.buffer.close()
		}
	}

	err = conditionError(ErrorConditionNotMet, OperationWaitStable, "region did not stabilize within bounded attempts", ErrConditionNotMet)
	return out, s.finishConditionFailure(ctx, OperationWaitStable, out.ConditionID, "", out.Status, out.Attempts, err)
}
