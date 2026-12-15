package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	robotgo "go.izoone.com/robotgo"
)

const (
	batchIDPrefix      = "batch-"
	batchHoldRefPrefix = "$hold:"
	maxBatchHoldAlias  = 64
)

var batchSerial atomic.Uint64

// BatchStep describes one sequential step inside a BatchRequest. Exactly one
// of Action, WaitMillis (>0), WaitColor, WaitChange, or WaitStable must be set.
// HoldAlias may be set only on a hold.acquire action step so later steps in the
// same batch can reference that lease via "$hold:<alias>".
type BatchStep struct {
	Action      *ActionRequest     `json:"action,omitempty"`
	HoldAlias   string             `json:"hold_alias,omitempty"`
	WaitMillis  int                `json:"wait_ms,omitempty"`
	WaitColor   *WaitColorRequest  `json:"wait_color,omitempty"`
	WaitChange  *WaitChangeRequest `json:"wait_change,omitempty"`
	WaitStable  *WaitStableRequest `json:"wait_stable,omitempty"`
	VisualGuard *BatchVisualGuard  `json:"visual_guard,omitempty"`
}

// BatchRequest executes a bounded sequence of actions and waits with an
// optional trailing desktop.view in a single roundtrip.
type BatchRequest struct {
	Steps        []BatchStep  `json:"steps"`
	TrailingView *ViewRequest `json:"trailing_view,omitempty"`
}

// BatchStepResult reports the outcome of one completed or failed step inside
// a BatchResult.
type BatchStepResult struct {
	Index       int                   `json:"index"`
	Action      *ActionResult         `json:"action,omitempty"`
	WaitMillis  int                   `json:"wait_ms,omitempty"`
	WaitColor   *WaitColorResult      `json:"wait_color,omitempty"`
	WaitChange  *WaitVisualResult     `json:"wait_change,omitempty"`
	WaitStable  *WaitVisualResult     `json:"wait_stable,omitempty"`
	VisualGuard *VisualJudgmentResult `json:"visual_guard,omitempty"`
	Error       *ActionError          `json:"error,omitempty"`
}

// BatchResult summarizes a dry-run or executed compound batch.
type BatchResult struct {
	BatchID         string            `json:"batch_id"`
	Status          ActionStatus      `json:"status"`
	Steps           []BatchStepResult `json:"steps"`
	FailedStepIndex *int              `json:"failed_step_index,omitempty"`
	Interrupted     bool              `json:"interrupted,omitempty"`
	ReleasedHolds   int               `json:"released_holds,omitempty"`
	DurationMillis  int64             `json:"duration_ms"`
	View            *ViewMetadata     `json:"view,omitempty"`
	Error           *ActionError      `json:"error,omitempty"`
}

func validBatchHoldAlias(alias string) bool {
	if len(alias) == 0 || len(alias) > maxBatchHoldAlias {
		return false
	}
	for i := 0; i < len(alias); i++ {
		ch := alias[i]
		isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if !isAlphaNum && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

func parseBatchHoldRef(value string) (string, bool) {
	if !strings.HasPrefix(value, batchHoldRefPrefix) {
		return "", false
	}
	return strings.TrimPrefix(value, batchHoldRefPrefix), true
}

func validateBatchRequestShape(request BatchRequest) error {
	if len(request.Steps) == 0 {
		return errors.New("batch requires at least one step")
	}
	declaredAliases := make(map[string]bool)
	for index, step := range request.Steps {
		kinds := 0
		if step.Action != nil {
			kinds++
		}
		if step.WaitMillis > 0 {
			kinds++
		}
		if step.WaitColor != nil {
			kinds++
		}
		if step.WaitChange != nil {
			kinds++
		}
		if step.WaitStable != nil {
			kinds++
		}
		if step.VisualGuard != nil {
			kinds++
		}
		if step.WaitMillis < 0 || step.WaitMillis > maxAgentBatchWaitMS {
			return fmt.Errorf("batch step %d wait_ms must be between 0 and %d", index, maxAgentBatchWaitMS)
		}
		if kinds != 1 {
			return fmt.Errorf("batch step %d must specify exactly one of action, wait_ms, wait_color, wait_change, wait_stable, or visual_guard", index)
		}
		if step.HoldAlias != "" {
			if step.Action == nil || step.Action.Operation != OperationHoldAcquire {
				return fmt.Errorf("batch step %d hold_alias is only allowed on hold.acquire steps", index)
			}
			if !validBatchHoldAlias(step.HoldAlias) {
				return fmt.Errorf("batch step %d hold_alias must match [a-zA-Z0-9_-]{1,%d}", index, maxBatchHoldAlias)
			}
			if _, exists := declaredAliases[step.HoldAlias]; exists {
				return fmt.Errorf("batch step %d duplicates hold_alias %q", index, step.HoldAlias)
			}
			declaredAliases[step.HoldAlias] = true
		}
		if step.Action != nil {
			if err := validateBatchActionHoldRefs(index, *step.Action, declaredAliases); err != nil {
				return err
			}
		}
	}
	if request.TrailingView != nil {
		if alias, ok := parseBatchHoldRef(request.TrailingView.RequireHoldID); ok {
			active, declared := declaredAliases[alias]
			if !declared {
				return fmt.Errorf("batch trailing_view references undeclared hold alias %q", alias)
			}
			if !active {
				return fmt.Errorf("batch trailing_view references already-released hold alias %q", alias)
			}
		}
	}
	return nil
}

func validateBatchActionHoldRefs(index int, action ActionRequest, aliases map[string]bool) error {
	checkRef := func(ref string) error {
		alias, ok := parseBatchHoldRef(ref)
		if !ok {
			return nil
		}
		active, declared := aliases[alias]
		if !declared {
			return fmt.Errorf("batch step %d references undeclared hold alias %q", index, alias)
		}
		if !active {
			return fmt.Errorf("batch step %d references already-released hold alias %q", index, alias)
		}
		return nil
	}
	if action.Move != nil {
		if err := checkRef(action.Move.RequireHoldID); err != nil {
			return err
		}
	}
	if action.MoveRelative != nil {
		if err := checkRef(action.MoveRelative.RequireHoldID); err != nil {
			return err
		}
	}
	if action.HoldRelease != nil {
		if alias, ok := parseBatchHoldRef(action.HoldRelease.HoldID); ok {
			if err := checkRef(action.HoldRelease.HoldID); err != nil {
				return err
			}
			aliases[alias] = false
		}
	}
	return nil
}

func cloneActionWithResolvedHoldRefs(req ActionRequest, aliases map[string]string, dryRun bool) (ActionRequest, bool) {
	cloned := req
	syntheticHoldRelease := false
	if req.Move != nil {
		mv := *req.Move
		if alias, ok := parseBatchHoldRef(mv.RequireHoldID); ok {
			if dryRun {
				mv.RequireHoldID = ""
			} else {
				mv.RequireHoldID = aliases[alias]
			}
		}
		cloned.Move = &mv
	}
	if req.MoveRelative != nil {
		mr := *req.MoveRelative
		if alias, ok := parseBatchHoldRef(mr.RequireHoldID); ok {
			if dryRun {
				mr.RequireHoldID = ""
			} else {
				mr.RequireHoldID = aliases[alias]
			}
		}
		cloned.MoveRelative = &mr
	}
	if req.HoldRelease != nil {
		hr := *req.HoldRelease
		if alias, ok := parseBatchHoldRef(hr.HoldID); ok {
			if dryRun {
				if req.Operation == OperationHoldRelease {
					syntheticHoldRelease = true
					hr.HoldID = holdIDPrefix + strings.Repeat("0", holdIDLength-len(holdIDPrefix))
				}
			} else {
				hr.HoldID = aliases[alias]
			}
		}
		cloned.HoldRelease = &hr
	}
	return cloned, syntheticHoldRelease
}

func cloneViewWithResolvedHoldRef(req ViewRequest, aliases map[string]string, dryRun bool) ViewRequest {
	cloned := req
	if alias, ok := parseBatchHoldRef(cloned.RequireHoldID); ok {
		if dryRun {
			cloned.RequireHoldID = ""
		} else {
			cloned.RequireHoldID = aliases[alias]
		}
	}
	return cloned
}

// DryRunBatch validates a compound batch without injecting input or consuming
// action quotas.
func (s *Session) DryRunBatch(ctx context.Context, request BatchRequest) (BatchResult, error) {
	result, _, err := s.runBatch(ctx, request, true)
	return result, err
}

// ExecuteBatch atomically executes a policy-bounded sequence of actions, waits,
// and an optional trailing desktop.view in a single roundtrip. Execution aborts
// fail-fast on the first failed step or Session.Interrupt and deterministically
// releases any batch-acquired holds that remain active on failure.
func (s *Session) ExecuteBatch(ctx context.Context, request BatchRequest) (BatchResult, *View, error) {
	return s.runBatch(ctx, request, false)
}

func (s *Session) runBatch(ctx context.Context, request BatchRequest, dryRun bool) (BatchResult, *View, error) {
	started := time.Now()
	batchID := fmt.Sprintf("%s%d", batchIDPrefix, batchSerial.Add(1))
	result := BatchResult{
		BatchID: batchID,
		Status:  ActionFailed,
		Steps:   make([]BatchStepResult, 0, len(request.Steps)),
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil {
		actionErr := newActionError(ErrorSessionClosed, "", "agent session is closed", ErrSessionClosed)
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}
	if err := validateBatchRequestShape(request); err != nil {
		actionErr := newActionError(ErrorInvalidInput, "", err.Error(), nil)
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}
	if s.policy.MaxBatchSteps == 0 || uint32(len(request.Steps)) > s.policy.MaxBatchSteps {
		actionErr := newActionError(ErrorPolicyDenied, "", "agent policy denied batch step count", ErrPolicyDenied)
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}

	select {
	case <-ctx.Done():
		_, actionErr := contextFailure(ctx, batchID, "", started)
		result.Error = extractActionError(actionErr)
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	case <-s.ctx.Done():
		_, actionErr := s.sessionFailure(batchID, "", started)
		result.Error = extractActionError(actionErr)
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	case <-s.actionGate:
	}
	defer func() {
		s.actionGate <- struct{}{}
	}()

	startGen, interruptCh := s.currentInterruptState()
	aliases := make(map[string]string)
	var acquiredHoldIDs []string
	releasedExplicit := make(map[string]bool)

	cleanupBatchHolds := func() (int, error) {
		if dryRun || len(acquiredHoldIDs) == 0 {
			return 0, nil
		}
		released := 0
		var cleanupErr error
		s.dispatchMu.Lock()
		defer s.dispatchMu.Unlock()
		for i := len(acquiredHoldIDs) - 1; i >= 0; i-- {
			holdID := acquiredHoldIDs[i]
			if releasedExplicit[holdID] {
				continue
			}
			record, ok := s.activeHolds[holdID]
			if !ok {
				continue
			}
			if record.timer != nil {
				record.timer.Stop()
				record.timer = nil
			}
			record.state = holdStateReleased
			delete(s.activeHolds, holdID)
			s.recordTerminalHoldStateLocked(holdID, holdStateReleased)
			if relErr := s.releasePressedInput(record.pressed); relErr != nil {
				cleanupErr = errors.Join(cleanupErr, relErr)
			} else {
				released++
			}
		}
		return released, cleanupErr
	}

	failBatch := func(stepIdx int, status ActionStatus, err error) (BatchResult, *View, error) {
		idx := stepIdx
		result.FailedStepIndex = &idx
		result.Status = status
		if errors.Is(err, ErrInterrupted) {
			result.Interrupted = true
		}
		released, cleanupErr := cleanupBatchHolds()
		result.ReleasedHolds = released
		actionErr := extractActionError(err)
		if actionErr == nil {
			code, msg := classifyBackendError(err)
			actionErr = newActionError(code, "", msg, err)
		}
		if cleanupErr != nil {
			result.Status = ActionUnverified
			cleanupActionErr := newActionError(ErrorCleanupFailed, "", "pressed input cleanup failed during batch abort", cleanupErr)
			result.Error = cleanupActionErr
			result.DurationMillis = time.Since(started).Milliseconds()
			return result, nil, errors.Join(actionErr, cleanupActionErr)
		}
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}

	if err := s.ensureOpen(); err != nil {
		actionErr := extractActionError(err)
		if actionErr == nil {
			code, msg := classifyBackendError(err)
			actionErr = newActionError(code, "", msg, err)
		}
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}
	if s.isInputTainted() {
		actionErr := newActionError(ErrorCleanupFailed, "", "pressed input cleanup failed; close the session before continuing", ErrInputCleanup)
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}
	if s.worker.isWedged() {
		actionErr := newActionError(ErrorBackendFailure, "", "OS input worker is wedged; close the session", ErrWorkerWedged)
		result.Error = actionErr
		result.DurationMillis = time.Since(started).Milliseconds()
		return result, nil, actionErr
	}

	for idx, step := range request.Steps {
		if err := s.checkInterrupted(startGen); err != nil {
			actionErr := newActionError(ErrorInterrupted, "", "agent operation interrupted", err)
			result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
			return failBatch(idx, ActionFailed, actionErr)
		}

		switch {
		case step.Action != nil:
			resolved, syntheticHoldRelease := cloneActionWithResolvedHoldRefs(*step.Action, aliases, dryRun)
			if dryRun && syntheticHoldRelease {
				// Validate full request shape (with placeholder hold ID), policy
				// authorization, and capability without rejecting the not-yet-minted
				// intra-batch alias hold ID.
				if err := validateRequest(resolved); err != nil {
					actionErr := newActionError(ErrorInvalidInput, OperationHoldRelease, err.Error(), nil)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if err := s.authorize(resolved); err != nil {
					actionErr := newActionError(ErrorPolicyDenied, OperationHoldRelease, "agent policy denied the action", err)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				capEntry, ok := s.capability(OperationHoldRelease)
				if !ok || !capEntry.Available {
					actionErr := newActionError(ErrorUnsupported, OperationHoldRelease, "operation is unavailable on the selected backend", nil)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				planned := ActionResult{
					ActionID:  fmt.Sprintf("action-%d", actionSerial.Add(1)),
					Operation: OperationHoldRelease,
					Status:    ActionPlanned,
					Backend:   capEntry.Backend,
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Action: &planned})
				continue
			}
			stepID := fmt.Sprintf("action-%d", actionSerial.Add(1))
			stepStarted := time.Now()
			actionRes, err := s.runWithActionGateHeld(ctx, resolved, dryRun, stepID, stepStarted, startGen, interruptCh)
			stepResult := BatchStepResult{Index: idx, Action: &actionRes}
			if err != nil {
				stepResult.Error = extractActionError(err)
				result.Steps = append(result.Steps, stepResult)
				status := ActionFailed
				if actionRes.Status == ActionUnverified {
					status = ActionUnverified
				}
				return failBatch(idx, status, err)
			}
			if !dryRun {
				if resolved.Operation == OperationHoldAcquire && actionRes.Hold != nil {
					acquiredHoldIDs = append(acquiredHoldIDs, actionRes.Hold.HoldID)
					if step.HoldAlias != "" {
						aliases[step.HoldAlias] = actionRes.Hold.HoldID
					}
				}
				if resolved.Operation == OperationHoldRelease && resolved.HoldRelease != nil {
					releasedExplicit[resolved.HoldRelease.HoldID] = true
				}
			}
			result.Steps = append(result.Steps, stepResult)

		case step.WaitMillis > 0:
			if !dryRun {
				if err := s.waitInterruptible(ctx, time.Duration(step.WaitMillis)*time.Millisecond, startGen, interruptCh); err != nil {
					code, msg := classifyBackendError(err)
					actionErr := newActionError(code, "", msg, err)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, WaitMillis: step.WaitMillis, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
			}
			result.Steps = append(result.Steps, BatchStepResult{Index: idx, WaitMillis: step.WaitMillis})

		case step.WaitColor != nil:
			if dryRun {
				if err := validateWaitColorRequest(*step.WaitColor); err != nil {
					actionErr := conditionError(ErrorInvalidInput, OperationWaitColor, "invalid color-wait request", err)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if err := s.authorizeCondition(OperationWaitColor, step.WaitColor.Confirmed); err != nil {
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: extractActionError(err)})
					return failBatch(idx, ActionFailed, err)
				}
				if _, allowed := s.policy.allowDisplay[step.WaitColor.Region.DisplayID]; !allowed {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitColor, "agent policy denied the wait display", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if err := validateCaptureRegion(step.WaitColor.Region, s.policy.MaxCapturePixels); err != nil {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitColor, "agent policy denied the wait capture size", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				planned := WaitColorResult{
					SchemaVersion: ConditionSchemaVersion,
					ConditionID:   newConditionID(),
					Status:        ConditionNotMatched,
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, WaitColor: &planned})
				continue
			}
			condResult := WaitColorResult{
				SchemaVersion: ConditionSchemaVersion,
				ConditionID:   newConditionID(),
				Status:        ConditionNotMatched,
			}
			if err := validateWaitColorRequest(*step.WaitColor); err != nil {
				actionErr := conditionError(ErrorInvalidInput, OperationWaitColor, "invalid color-wait request", err)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			waitRes, err := s.waitColorWithActionGateHeld(ctx, *step.WaitColor, condResult, startGen, interruptCh)
			stepResult := BatchStepResult{Index: idx, WaitColor: &waitRes}
			if err != nil {
				stepResult.Error = extractActionError(err)
				result.Steps = append(result.Steps, stepResult)
				return failBatch(idx, ActionFailed, err)
			}
			result.Steps = append(result.Steps, stepResult)

		case step.WaitChange != nil:
			if err := validateWaitChangeRequest(*step.WaitChange); err != nil {
				actionErr := conditionError(ErrorInvalidInput, OperationWaitChange, "invalid change-wait request", err)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if dryRun {
				if err := s.authorizeCondition(OperationWaitChange, step.WaitChange.Confirmed); err != nil {
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: extractActionError(err)})
					return failBatch(idx, ActionFailed, err)
				}
				if _, allowed := s.policy.allowDisplay[step.WaitChange.Region.DisplayID]; !allowed {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitChange, "agent policy denied the wait display", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if err := validateCaptureRegion(step.WaitChange.Region, s.policy.MaxCapturePixels); err != nil {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitChange, "agent policy denied the wait capture size", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				planned := WaitVisualResult{
					SchemaVersion: ConditionSchemaVersion,
					ConditionID:   newConditionID(),
					Operation:     OperationWaitChange,
					Status:        ConditionNotMatched,
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, WaitChange: &planned})
				continue
			}
			condResult := WaitVisualResult{
				SchemaVersion: ConditionSchemaVersion,
				ConditionID:   newConditionID(),
				Operation:     OperationWaitChange,
				Status:        ConditionNotMatched,
			}
			waitRes, err := s.waitChangeWithActionGateHeld(ctx, *step.WaitChange, condResult, startGen, interruptCh)
			stepResult := BatchStepResult{Index: idx, WaitChange: &waitRes}
			if err != nil {
				stepResult.Error = extractActionError(err)
				result.Steps = append(result.Steps, stepResult)
				return failBatch(idx, ActionFailed, err)
			}
			result.Steps = append(result.Steps, stepResult)

		case step.WaitStable != nil:
			if err := validateWaitStableRequest(*step.WaitStable); err != nil {
				actionErr := conditionError(ErrorInvalidInput, OperationWaitStable, "invalid stability-wait request", err)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if dryRun {
				if err := s.authorizeCondition(OperationWaitStable, step.WaitStable.Confirmed); err != nil {
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: extractActionError(err)})
					return failBatch(idx, ActionFailed, err)
				}
				if _, allowed := s.policy.allowDisplay[step.WaitStable.Region.DisplayID]; !allowed {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitStable, "agent policy denied the wait display", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if err := validateCaptureRegion(step.WaitStable.Region, s.policy.MaxCapturePixels); err != nil {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitStable, "agent policy denied the wait capture size", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				if time.Duration(step.WaitStable.StableMillis)*time.Millisecond > s.effectiveWaitTimeout(step.WaitStable.TimeoutMillis) {
					actionErr := conditionError(ErrorPolicyDenied, OperationWaitStable, "stable_ms exceeds wait timeout policy", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
				planned := WaitVisualResult{
					SchemaVersion: ConditionSchemaVersion,
					ConditionID:   newConditionID(),
					Operation:     OperationWaitStable,
					Status:        ConditionNotMatched,
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, WaitStable: &planned})
				continue
			}
			condResult := WaitVisualResult{
				SchemaVersion: ConditionSchemaVersion,
				ConditionID:   newConditionID(),
				Operation:     OperationWaitStable,
				Status:        ConditionNotMatched,
			}
			waitRes, err := s.waitStableWithActionGateHeld(ctx, *step.WaitStable, condResult, startGen, interruptCh)
			stepResult := BatchStepResult{Index: idx, WaitStable: &waitRes}
			if err != nil {
				stepResult.Error = extractActionError(err)
				result.Steps = append(result.Steps, stepResult)
				return failBatch(idx, ActionFailed, err)
			}
			result.Steps = append(result.Steps, stepResult)

		case step.VisualGuard != nil:
			guard := step.VisualGuard
			if err := validateVisualJudgmentQuestions(guard.Questions); err != nil {
				actionErr := analysisError(OperationJudgeVisual, ErrorInvalidInput, err.Error(), nil)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			retain := true
			viewFormat := ViewFormatPNG
			if _, ok := s.policy.allowViewFormat[ViewFormatJPEG]; ok {
				viewFormat = ViewFormatJPEG
			}
			viewReq := ViewRequest{
				Region:                  guard.Region,
				FullDisplayID:           guard.FullDisplayID,
				Confirmed:               guard.Confirmed,
				Format:                  viewFormat,
				RetainObservation:       &retain,
				RequireFreshAfterAction: true,
			}
			if _, allowed := s.policy.allowOperation[OperationJudgeVisual]; !allowed {
				actionErr := analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy denied desktop.judge-visual", ErrPolicyDenied)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if _, required := s.policy.requireConfirmation[OperationJudgeVisual]; required && !guard.Confirmed {
				actionErr := analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy requires desktop.judge-visual confirmation", ErrPolicyDenied)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if !s.policy.AllowFullViewAnalysis {
				actionErr := analysisError(OperationJudgeVisual, ErrorPolicyDenied, "agent policy denied full-view visual judgment", ErrPolicyDenied)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if guard.Region != nil {
				if err := validateCaptureRegion(*guard.Region, s.policy.MaxAnalysisPixels); err != nil {
					actionErr := analysisError(OperationJudgeVisual, ErrorPolicyDenied, "visual guard region exceeds max analysis pixels", ErrPolicyDenied)
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
					return failBatch(idx, ActionFailed, actionErr)
				}
			}
			if s.visualJudgment == nil {
				actionErr := analysisError(OperationJudgeVisual, ErrorUnsupported, "no visual judgment provider is configured", robotgo.ErrNotSupported)
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: actionErr})
				return failBatch(idx, ActionFailed, actionErr)
			}
			if dryRun {
				if err := s.authorizeView(viewReq); err != nil {
					result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: extractActionError(err)})
					return failBatch(idx, ActionFailed, err)
				}
				planned := VisualJudgmentResult{
					SchemaVersion: VisualJudgmentSchemaVersion,
					JudgmentID:    newJudgmentID(),
					Provider:      s.visualJudgment.Name(),
					Model:         s.visualJudgment.Model(),
					Untrusted:     true,
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, VisualGuard: &planned})
				continue
			}
			guardCtx, guardCancel := context.WithCancel(ctx)
			stopInterruptWatch := make(chan struct{})
			go func() {
				select {
				case <-interruptCh:
					guardCancel()
				case <-stopInterruptWatch:
				}
			}()
			guardView, err := s.viewWithActionGateHeld(guardCtx, viewReq)
			if err != nil {
				close(stopInterruptWatch)
				guardCancel()
				if guardView != nil {
					if !guardView.Metadata.Unchanged && guardView.Metadata.ObservationID != "" {
						_ = s.ReleaseObservation(guardView.Metadata.ObservationID)
					}
					_ = guardView.Close()
				}
				if s.ctx.Err() == nil && s.checkInterrupted(startGen) != nil {
					err = analysisError(OperationJudgeVisual, ErrorInterrupted, "agent operation interrupted", ErrInterrupted)
				}
				result.Steps = append(result.Steps, BatchStepResult{Index: idx, Error: extractActionError(err)})
				return failBatch(idx, ActionFailed, err)
			}
			obsID := guardView.Metadata.ObservationID
			_ = guardView.Close()
			judgeRes, err := s.judgeVisualCore(guardCtx, VisualJudgmentRequest{
				ObservationID: obsID,
				Questions:     guard.Questions,
				Confirmed:     guard.Confirmed,
			}, VisualJudgmentResult{
				SchemaVersion: VisualJudgmentSchemaVersion,
				JudgmentID:    newJudgmentID(),
				ObservationID: obsID,
				Untrusted:     true,
			})
			close(stopInterruptWatch)
			guardCancel()
			_ = s.ReleaseObservation(obsID)
			judgeRes.EvidenceID = ""
			stepResult := BatchStepResult{Index: idx, VisualGuard: &judgeRes}
			if err != nil {
				if s.ctx.Err() == nil && s.checkInterrupted(startGen) != nil {
					err = analysisError(OperationJudgeVisual, ErrorInterrupted, "agent operation interrupted", ErrInterrupted)
				}
				stepResult.Error = extractActionError(err)
				result.Steps = append(result.Steps, stepResult)
				return failBatch(idx, ActionFailed, err)
			}
			if !judgeRes.AllPassed {
				actionErr := analysisError(OperationJudgeVisual, ErrorConditionNotMet, "visual guard condition was not satisfied", ErrConditionNotMet)
				stepResult.Error = actionErr
				result.Steps = append(result.Steps, stepResult)
				return failBatch(idx, ActionFailed, actionErr)
			}
			result.Steps = append(result.Steps, stepResult)
		}
	}

	var trailingView *View
	if request.TrailingView != nil {
		resolvedView := cloneViewWithResolvedHoldRef(*request.TrailingView, aliases, dryRun)
		if dryRun {
			if err := s.authorizeView(resolvedView); err != nil {
				actionErr := extractActionError(err)
				result.Status = ActionFailed
				result.Error = actionErr
				result.DurationMillis = time.Since(started).Milliseconds()
				return result, nil, err
			}
		} else {
			if err := s.checkInterrupted(startGen); err != nil {
				actionErr := newActionError(ErrorInterrupted, OperationView, "agent operation interrupted", err)
				result.Status = ActionFailed
				result.Interrupted = true
				released, cleanupErr := cleanupBatchHolds()
				result.ReleasedHolds = released
				if cleanupErr != nil {
					result.Status = ActionUnverified
					cleanupActionErr := newActionError(ErrorCleanupFailed, "", "pressed input cleanup failed during batch abort", cleanupErr)
					result.Error = cleanupActionErr
					result.DurationMillis = time.Since(started).Milliseconds()
					return result, nil, errors.Join(actionErr, cleanupActionErr)
				}
				result.Error = actionErr
				result.DurationMillis = time.Since(started).Milliseconds()
				return result, nil, actionErr
			}
			view, err := s.viewWithActionGateHeld(ctx, resolvedView)
			if err != nil {
				if view != nil {
					if !view.Metadata.Unchanged && view.Metadata.ObservationID != "" {
						_ = s.ReleaseObservation(view.Metadata.ObservationID)
					}
					_ = view.Close()
				}
				result.Status = ActionFailed
				released, cleanupErr := cleanupBatchHolds()
				result.ReleasedHolds = released
				actionErr := extractActionError(err)
				if actionErr == nil {
					code, msg := classifyBackendError(err)
					actionErr = newActionError(code, OperationView, msg, err)
				}
				if cleanupErr != nil {
					result.Status = ActionUnverified
					cleanupActionErr := newActionError(ErrorCleanupFailed, "", "pressed input cleanup failed during batch abort", cleanupErr)
					result.Error = cleanupActionErr
					result.DurationMillis = time.Since(started).Milliseconds()
					return result, nil, errors.Join(actionErr, cleanupActionErr)
				}
				result.Error = actionErr
				result.DurationMillis = time.Since(started).Milliseconds()
				return result, nil, actionErr
			}
			trailingView = view
			meta := view.Metadata
			result.View = &meta
		}
	}

	if dryRun {
		result.Status = ActionPlanned
	} else {
		result.Status = ActionSucceeded
	}
	result.DurationMillis = time.Since(started).Milliseconds()
	return result, trailingView, nil
}

func extractActionError(err error) *ActionError {
	if err == nil {
		return nil
	}
	var actionErr *ActionError
	if errors.As(err, &actionErr) {
		return actionErr
	}
	return nil
}
