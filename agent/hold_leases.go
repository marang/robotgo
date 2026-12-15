package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	robotgo "go.izoone.com/robotgo"
)

const (
	holdIDPrefix        = "hold-"
	holdIDRandomBytes   = 16
	holdIDLength        = len(holdIDPrefix) + holdIDRandomBytes*2
	maxHoldLeaseHistory = 1024
)

type holdLeaseState uint8

const (
	holdStateActive holdLeaseState = iota + 1
	holdStateReleased
	holdStateExpired
)

type holdLeaseRecord struct {
	id        string
	pressed   pressedInput
	expiresAt time.Time
	state     holdLeaseState
	timer     *time.Timer
}

func validHoldTargetKind(kind HoldTargetKind) bool {
	switch kind {
	case HoldTargetMouseButton, HoldTargetModifier, HoldTargetKey:
		return true
	default:
		return false
	}
}

func validHoldID(id string) bool {
	if len(id) != holdIDLength || !strings.HasPrefix(id, holdIDPrefix) {
		return false
	}
	for _, ch := range id[len(holdIDPrefix):] {
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')
		if !isHex {
			return false
		}
	}
	return true
}

func newHoldID() (string, error) {
	var raw [holdIDRandomBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("agent: generate hold lease ID: %w", err)
	}
	return holdIDPrefix + hex.EncodeToString(raw[:]), nil
}

func holdAcquireHasStartPoint(action HoldAcquireAction) bool {
	return action.StartX != nil || action.StartY != nil || action.DisplayID != nil
}

func holdAcquireCompleteStartPoint(action HoldAcquireAction) bool {
	return action.StartX != nil && action.StartY != nil && action.DisplayID != nil
}

func validateHoldAcquireAction(action *HoldAcquireAction) error {
	if action == nil {
		return errors.New("hold.acquire payload does not match operation")
	}
	if !validHoldTargetKind(action.Kind) {
		return errors.New("hold.acquire requires a valid target kind (mouse-button, modifier, or key)")
	}
	if action.DurationMillis <= 0 {
		return errors.New("hold.acquire requires a positive duration_ms")
	}
	if action.TargetAppID != "" && !validWindowAppID(action.TargetAppID) {
		return errors.New("hold.acquire target_app_id must be a bounded valid UTF-8 identifier without control characters or surrounding whitespace")
	}
	if holdAcquireHasStartPoint(*action) {
		if action.Kind != HoldTargetMouseButton {
			return errors.New("hold.acquire start coordinates are only supported for mouse-button holds")
		}
		if !holdAcquireCompleteStartPoint(*action) || *action.DisplayID < 0 {
			return errors.New("hold.acquire start coordinates require start_x, start_y, and a non-negative display_id")
		}
	}
	switch action.Kind {
	case HoldTargetMouseButton:
		if !validMouseButton(action.Button) || action.Modifier != "" || action.Key != "" {
			return errors.New("mouse-button hold requires one valid mouse button and no key or modifier")
		}
	case HoldTargetModifier:
		if !validKeyModifier(action.Modifier) || action.Button != "" || action.Key != "" {
			return errors.New("modifier hold requires one canonical modifier and no button or key")
		}
	case HoldTargetKey:
		if !validChordKey(action.Key) || action.Button != "" || action.Modifier != "" {
			return errors.New("key hold requires one canonical supported key and no button or modifier")
		}
	}
	return nil
}

func holdPressedInputForAction(action HoldAcquireAction) pressedInput {
	switch action.Kind {
	case HoldTargetMouseButton:
		return pressedInput{button: action.Button}
	case HoldTargetModifier:
		return pressedInput{key: robotGoKeyModifier(action.Modifier), keyboard: true}
	case HoldTargetKey:
		return pressedInput{key: action.Key, keyboard: true}
	default:
		return pressedInput{}
	}
}

func (s *Session) authorizeHoldAcquire(action HoldAcquireAction) error {
	if action.DurationMillis > s.policy.MaxHoldMillis {
		return ErrPolicyDenied
	}
	switch action.Kind {
	case HoldTargetMouseButton:
		if _, allowed := s.policy.allowButton[action.Button]; !allowed {
			return ErrPolicyDenied
		}
		if action.DisplayID != nil {
			if _, allowed := s.policy.allowDisplay[*action.DisplayID]; !allowed {
				return ErrPolicyDenied
			}
		}
	case HoldTargetModifier:
		if _, allowed := s.policy.allowModifier[action.Modifier]; !allowed {
			return ErrPolicyDenied
		}
	case HoldTargetKey:
		if _, allowed := s.policy.allowKey[action.Key]; !allowed {
			return ErrPolicyDenied
		}
	default:
		return ErrPolicyDenied
	}
	return s.authorizeActiveFocusTarget(action.TargetAppID)
}

func (s *Session) recordTerminalHoldStateLocked(holdID string, state holdLeaseState) {
	if _, exists := s.holdHistory[holdID]; !exists {
		if len(s.holdHistoryOrder) >= maxHoldLeaseHistory {
			evict := s.holdHistoryOrder[0]
			s.holdHistoryOrder = s.holdHistoryOrder[1:]
			delete(s.holdHistory, evict)
		}
		s.holdHistoryOrder = append(s.holdHistoryOrder, holdID)
	}
	s.holdHistory[holdID] = state
}

func (s *Session) earliestActiveHoldExpiryLocked() (time.Time, bool) {
	var (
		earliest time.Time
		found    bool
	)
	for _, record := range s.activeHolds {
		if !found || record.expiresAt.Before(earliest) {
			earliest = record.expiresAt
			found = true
		}
	}
	return earliest, found
}

func (s *Session) expireDueHoldsLocked(now time.Time) bool {
	if len(s.activeHolds) == 0 {
		return false
	}
	released := false
	// Walk pressedInputs from top to bottom so simultaneous expirations release
	// strictly in reverse acquisition (LIFO) order.
	for i := len(s.pressedInputs) - 1; i >= 0; i-- {
		pressed := s.pressedInputs[i]
		record := s.findActiveHoldByInputLocked(pressed)
		if record == nil || now.Before(record.expiresAt) {
			continue
		}
		s.expireHoldRecordLocked(record)
		released = true
	}
	for _, record := range s.activeHolds {
		if !now.Before(record.expiresAt) {
			s.expireHoldRecordLocked(record)
			released = true
		}
	}
	return released
}

func (s *Session) findActiveHoldByInputLocked(pressed pressedInput) *holdLeaseRecord {
	for _, record := range s.activeHolds {
		if record.pressed.keyboard == pressed.keyboard &&
			record.pressed.button == pressed.button &&
			record.pressed.key == pressed.key &&
			record.pressed.targetPID == pressed.targetPID &&
			sameModifiers(record.pressed.modifiers, pressed.modifiers) {
			return record
		}
	}
	return nil
}

func (s *Session) expireHoldRecordLocked(record *holdLeaseRecord) {
	if record == nil || record.state != holdStateActive {
		return
	}
	if record.timer != nil {
		record.timer.Stop()
		record.timer = nil
	}
	record.state = holdStateExpired
	delete(s.activeHolds, record.id)
	s.recordTerminalHoldStateLocked(record.id, holdStateExpired)
	_ = s.releasePressedInput(record.pressed)
}

func (s *Session) expireHoldLease(holdID string) {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	record, ok := s.activeHolds[holdID]
	if !ok {
		return
	}
	s.expireHoldRecordLocked(record)
}

func (s *Session) checkActiveHoldConflict(request ActionRequest) error {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	s.expireDueHoldsLocked(s.now())
	if s.inputTainted {
		return ErrInputCleanup
	}
	return s.checkActiveHoldConflictLocked(request)
}

func (s *Session) checkActiveHoldConflictLocked(request ActionRequest) error {
	if len(s.pressedInputs) == 0 {
		return nil
	}
	switch request.Operation {
	case OperationClick:
		if request.Click != nil && s.pressedInputIndex(pressedInput{button: request.Click.Button}) >= 0 {
			return ErrPolicyDenied
		}
	case OperationDrag:
		if request.Drag != nil && s.pressedInputIndex(pressedInput{button: request.Drag.Button}) >= 0 {
			return ErrPolicyDenied
		}
	case OperationKeyChord:
		if request.KeyChord == nil {
			return nil
		}
		if s.pressedInputIndex(pressedInput{key: request.KeyChord.Key, keyboard: true}) >= 0 {
			return ErrPolicyDenied
		}
		for _, mod := range request.KeyChord.Modifiers {
			if s.pressedInputIndex(pressedInput{key: robotGoKeyModifier(mod), keyboard: true}) >= 0 {
				return ErrPolicyDenied
			}
		}
	}
	return nil
}

func (s *Session) validateHoldAcquireTargets(ctx context.Context, action HoldAcquireAction) error {
	if holdAcquireCompleteStartPoint(action) {
		if err := s.validateMoveTarget(ctx, MoveAction{
			X:         *action.StartX,
			Y:         *action.StartY,
			DisplayID: *action.DisplayID,
		}); err != nil {
			return err
		}
	}
	if err := s.verifyActiveFocusGate(ctx, action.TargetAppID); err != nil {
		return err
	}
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	s.expireDueHoldsLocked(s.now())
	if s.inputTainted {
		return ErrInputCleanup
	}
	if uint32(len(s.activeHolds)) >= s.policy.MaxConcurrentHolds {
		return ErrPolicyDenied
	}
	desired := holdPressedInputForAction(action)
	if s.pressedInputIndex(desired) >= 0 {
		return ErrPolicyDenied
	}
	return nil
}

func (s *Session) validateRequiredHold(holdID string) error {
	if holdID == "" {
		return nil
	}
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	return s.validateRequiredHoldLocked(holdID)
}

func (s *Session) validateRequiredHoldLocked(holdID string) error {
	if holdID == "" {
		return nil
	}
	if !validHoldID(holdID) {
		return ErrHoldInvalid
	}
	now := s.now()
	s.expireDueHoldsLocked(now)
	if s.inputTainted {
		return ErrInputCleanup
	}
	if record, ok := s.activeHolds[holdID]; ok {
		if !now.Before(record.expiresAt) {
			s.expireHoldRecordLocked(record)
			if s.inputTainted {
				return ErrInputCleanup
			}
			return ErrHoldExpired
		}
		return nil
	}
	if state, ok := s.holdHistory[holdID]; ok {
		switch state {
		case holdStateExpired:
			return ErrHoldExpired
		case holdStateReleased:
			return ErrHoldReleased
		}
	}
	return ErrHoldInvalid
}

func (s *Session) executeHoldAcquire(ctx context.Context, action HoldAcquireAction, recheckFocus bool) (*HoldLease, error) {
	if err := s.executionError(ctx); err != nil {
		return nil, err
	}
	now := s.now()
	s.expireDueHoldsLocked(now)
	if s.inputTainted {
		return nil, ErrInputCleanup
	}
	if uint32(len(s.activeHolds)) >= s.policy.MaxConcurrentHolds {
		return nil, ErrPolicyDenied
	}
	desired := holdPressedInputForAction(action)
	if s.pressedInputIndex(desired) >= 0 {
		return nil, ErrPolicyDenied
	}
	if recheckFocus {
		if err := s.verifyActiveFocusGate(ctx, action.TargetAppID); err != nil {
			return nil, err
		}
		if err := s.executionError(ctx); err != nil {
			return nil, err
		}
	}

	holdID, err := newHoldID()
	if err != nil {
		return nil, err
	}

	moved := false
	if holdAcquireCompleteStartPoint(action) {
		if err := s.doBackendMutation(ctx, func() error {
			return s.driver.MoveImmediate(*action.StartX, *action.StartY, *action.DisplayID)
		}); err != nil {
			return nil, ambiguousMutationError(err)
		}
		moved = true
		if err := s.executionError(ctx); err != nil {
			return nil, errors.Join(errPartialAction, err)
		}
	}

	var (
		pressed  pressedInput
		pressErr error
	)
	switch action.Kind {
	case HoldTargetMouseButton:
		pressed, pressErr = s.pressMouse(ctx, action.Button)
	case HoldTargetModifier:
		pressed, pressErr = s.pressKey(ctx, robotGoKeyModifier(action.Modifier), nil, 0)
	case HoldTargetKey:
		pressed, pressErr = s.pressKey(ctx, action.Key, nil, 0)
	}
	if pressErr != nil {
		if inputDownKnownNotApplied(pressErr) {
			if moved {
				return nil, errors.Join(errPartialAction, pressErr)
			}
			return nil, pressErr
		}
		return nil, errors.Join(errPartialAction, pressErr, s.releasePressedInput(pressed))
	}
	if err := s.executionError(ctx); err != nil {
		return nil, errors.Join(errPartialAction, err, s.releasePressedInput(pressed))
	}

	ttl := time.Duration(action.DurationMillis) * time.Millisecond
	expiresAt := s.now().Add(ttl).UTC()
	record := &holdLeaseRecord{
		id:        holdID,
		pressed:   pressed,
		expiresAt: expiresAt,
		state:     holdStateActive,
	}
	record.timer = time.AfterFunc(ttl, func() {
		s.expireHoldLease(holdID)
	})
	s.activeHolds[holdID] = record
	return &HoldLease{HoldID: holdID, ExpiresAt: expiresAt}, nil
}

func (s *Session) executeHoldRelease(ctx context.Context, action HoldReleaseAction) error {
	if err := s.executionError(ctx); err != nil {
		return err
	}
	if err := s.validateRequiredHoldLocked(action.HoldID); err != nil {
		return err
	}
	record := s.activeHolds[action.HoldID]
	if record.timer != nil {
		record.timer.Stop()
		record.timer = nil
	}
	record.state = holdStateReleased
	delete(s.activeHolds, record.id)
	s.recordTerminalHoldStateLocked(record.id, holdStateReleased)
	return s.releasePressedInput(record.pressed)
}

func (s *Session) stopAllHoldTimersLocked(targetState holdLeaseState) {
	for id, record := range s.activeHolds {
		if record.timer != nil {
			record.timer.Stop()
			record.timer = nil
		}
		record.state = targetState
		delete(s.activeHolds, id)
		s.recordTerminalHoldStateLocked(id, targetState)
	}
}

func (s *Session) clearHoldHistoryLocked() {
	clear(s.holdHistory)
	s.holdHistoryOrder = nil
}

func (s *Session) releaseAllHoldsOnSessionDone() {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	s.stopAllHoldTimersLocked(holdStateExpired)
	_ = s.releaseAllInputs()
}

func (s *Session) isInputTainted() bool {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	return s.inputTainted
}

func holdAcquireTargetKindsForPolicy(policy Policy, capabilities robotgo.RuntimeCapabilities) []HoldTargetKind {
	_, holdAllowed := policy.allowOperation[OperationHoldAcquire]
	kinds := make([]HoldTargetKind, 0, 3)
	if capabilities.Mouse.Available && (!holdAllowed || len(policy.allowButton) > 0) {
		kinds = append(kinds, HoldTargetMouseButton)
	}
	if capabilities.Keyboard.Available && (!holdAllowed || len(policy.allowModifier) > 0) {
		kinds = append(kinds, HoldTargetModifier)
	}
	if capabilities.Keyboard.Available && (!holdAllowed || len(policy.allowKey) > 0) {
		kinds = append(kinds, HoldTargetKey)
	}
	return kinds
}

func holdBaseFeatureForPolicy(
	policy Policy,
	capabilities robotgo.RuntimeCapabilities,
	kinds []HoldTargetKind,
) robotgo.FeatureCapability {
	if slices.Contains(kinds, HoldTargetMouseButton) {
		return capabilities.Mouse
	}
	if len(kinds) > 0 {
		return capabilities.Keyboard
	}
	_, holdAllowed := policy.allowOperation[OperationHoldAcquire]
	if holdAllowed && len(policy.allowButton) == 0 && (len(policy.allowModifier) > 0 || len(policy.allowKey) > 0) {
		return capabilities.Keyboard
	}
	return capabilities.Mouse
}

func holdAcquireCapability(policy Policy, capabilities robotgo.RuntimeCapabilities) OperationCapability {
	feature, modes, kinds := holdAcquireFeatureForPolicy(policy, capabilities)
	capability := elevatedOperationCapability(OperationHoldAcquire, policy, feature)
	capability.FocusScopeModes = modes
	capability.WindowTitleMatchModes = append([]WindowTitleMatchMode(nil), allWindowTitleMatchModes...)
	capability.UnscopedFocusAllowed = policy.AllowUnscopedFocus
	capability.HoldTargetKinds = kinds
	capability.MaxHoldMillis = policy.MaxHoldMillis
	capability.MaxConcurrentHolds = policy.MaxConcurrentHolds
	return capability
}

func holdAcquireFeatureForPolicy(
	policy Policy,
	capabilities robotgo.RuntimeCapabilities,
) (robotgo.FeatureCapability, []FocusScopeMode, []HoldTargetKind) {
	kinds := holdAcquireTargetKindsForPolicy(policy, capabilities)
	baseFeature := holdBaseFeatureForPolicy(policy, capabilities, kinds)
	if len(kinds) == 0 {
		baseFeature.Available = false
		return baseFeature, nil, nil
	}
	_, policyAllowed := policy.allowOperation[OperationHoldAcquire]
	modes := focusScopeModesForPolicy(policy, capabilities, true, false, policyAllowed)
	if len(modes) == 0 {
		feature := baseFeature
		feature.Available = false
		feature.Reason = robotgo.ErrNotSupported.Error() +
			": active-window app-identity verification is unavailable on the selected backend"
		feature.Notes = "use Sway, Hyprland, or X11 for active-window app_id/WM_CLASS matching, or opt in to allow_unscoped_focus in an isolated session"
		return feature, nil, nil
	}
	return baseFeature, modes, kinds
}

func holdReleaseCapability(policy Policy, capabilities robotgo.RuntimeCapabilities) OperationCapability {
	kinds := holdAcquireTargetKindsForPolicy(policy, capabilities)
	feature := holdBaseFeatureForPolicy(policy, capabilities, kinds)
	if len(kinds) == 0 {
		feature.Available = false
	}
	return operationCapability(OperationHoldRelease, policy, feature)
}
