package agent

import (
	"context"
	"errors"
	"math"
	"time"

	robotgo "go.izoone.com/robotgo"
)

const maxDragInterpolationSteps = 120

var errPartialAction = errors.New("agent action may have partially executed")

func ambiguousMutationError(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(errPartialAction, err)
}

func (s *Session) clickMutationError(button MouseButton, err error) error {
	if err == nil {
		return nil
	}
	if !errors.Is(err, robotgo.ErrInputReleasePending) {
		return ambiguousMutationError(err)
	}
	s.pressedInputs = append(s.pressedInputs, pressedInput{button: button})
	s.inputTainted = true
	return errors.Join(errPartialAction, ErrInputCleanup, err)
}

func scrollDistance(action ScrollAction) uint64 {
	perEvent := saturatingAdd(absIntMagnitude(action.DeltaX), absIntMagnitude(action.DeltaY))
	return saturatingMultiply(perEvent, uint64(action.Events))
}

func dragDistance(action DragAction) uint64 {
	deltaX := axisDistance(action.StartX, action.EndX)
	deltaY := axisDistance(action.StartY, action.EndY)
	if deltaX > maxAgentDragDistance || deltaY > maxAgentDragDistance {
		return maxAgentDragDistance + 1
	}
	return uint64(math.Ceil(math.Hypot(float64(deltaX), float64(deltaY))))
}

func relativeMoveDistance(action MoveRelativeAction) uint64 {
	deltaX := absIntMagnitude(action.DX)
	deltaY := absIntMagnitude(action.DY)
	if deltaX > maxAgentRelativeDistance || deltaY > maxAgentRelativeDistance {
		return maxAgentRelativeDistance + 1
	}
	return uint64(math.Ceil(math.Hypot(float64(deltaX), float64(deltaY))))
}

func relativeMoveSteps(action MoveRelativeAction, maxPolicySteps uint32) int {
	if action.Steps > 0 {
		return int(action.Steps)
	}
	if action.DurationMillis == 0 {
		return 1
	}
	distance := relativeMoveDistance(action)
	if distance <= 1 {
		return 1
	}
	limit := uint64(maxAgentRelativeSteps)
	if maxPolicySteps > 0 && uint64(maxPolicySteps) < limit {
		limit = uint64(maxPolicySteps)
	}
	if distance > limit {
		return int(limit)
	}
	return int(distance)
}

func interpolateRelativeOffset(total, step, steps int) int {
	if step >= steps {
		return total
	}
	return int((int64(total) * int64(step)) / int64(steps))
}

func axisDistance(left, right int) uint64 {
	if left >= right {
		return uint64(left) - uint64(right)
	}
	return uint64(right) - uint64(left)
}

func absIntMagnitude(value int) uint64 {
	if value >= 0 {
		return uint64(value)
	}
	return uint64(-(value + 1)) + 1
}

func saturatingAdd(left, right uint64) uint64 {
	result := left + right
	if result < left {
		return ^uint64(0)
	}
	return result
}

func saturatingMultiply(left, right uint64) uint64 {
	if left != 0 && right > ^uint64(0)/left {
		return ^uint64(0)
	}
	return left * right
}

func clickHasPoint(action ClickAction) bool {
	return action.X != nil || action.Y != nil || action.DisplayID != nil
}

func clickCompletePoint(action ClickAction) bool {
	return action.X != nil && action.Y != nil && action.DisplayID != nil
}

func (s *Session) validateActionRate() error {
	if s.policy.MinActionIntervalMillis == 0 || s.lastAction.IsZero() {
		return nil
	}
	elapsed := s.now().Sub(s.lastAction)
	if elapsed < 0 || elapsed < time.Duration(s.policy.MinActionIntervalMillis)*time.Millisecond {
		return ErrPolicyDenied
	}
	return nil
}

func (s *Session) waitOrValidateActionRate(ctx context.Context, dryRun bool, startGen uint64, interruptCh <-chan struct{}) error {
	if s.policy.MinActionIntervalMillis == 0 || s.lastAction.IsZero() {
		return nil
	}
	minimum := time.Duration(s.policy.MinActionIntervalMillis) * time.Millisecond
	elapsed := s.now().Sub(s.lastAction)
	if elapsed >= minimum {
		return nil
	}
	if !s.policy.PaceActionInterval || dryRun {
		return ErrPolicyDenied
	}
	if elapsed < 0 {
		return ErrPolicyDenied
	}
	remaining := minimum - elapsed
	return s.waitInterruptible(ctx, remaining, startGen, interruptCh)
}

func (s *Session) waitInterruptible(ctx context.Context, duration time.Duration, startGen uint64, interruptCh <-chan struct{}) error {
	if err := s.checkInterrupted(startGen); err != nil {
		return err
	}
	if duration <= 0 {
		return s.executionError(ctx)
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return s.executionError(ctx)
	case <-interruptCh:
		if err := s.executionError(ctx); err != nil {
			return err
		}
		return ErrInterrupted
	case <-timer.C:
		if err := s.executionError(ctx); err != nil {
			return err
		}
		if err := s.checkInterrupted(startGen); err != nil {
			return err
		}
		return nil
	}
}

func (s *Session) executionError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return context.DeadlineExceeded
		}
		return ErrSessionClosed
	}
	return nil
}

func (s *Session) waitForExecution(ctx context.Context, duration time.Duration, requireHoldID string, startGen uint64, interruptCh <-chan struct{}) error {
	if err := s.checkInterrupted(startGen); err != nil {
		return err
	}
	s.expireDueHoldsLocked(s.now())
	if s.inputTainted {
		return ErrInputCleanup
	}
	if err := s.validateRequiredHoldLocked(requireHoldID); err != nil {
		return err
	}
	if duration <= 0 {
		return s.executionError(ctx)
	}
	deadline := s.now().Add(duration)
	for {
		if err := s.checkInterrupted(startGen); err != nil {
			return err
		}
		now := s.now()
		s.expireDueHoldsLocked(now)
		if s.inputTainted {
			return ErrInputCleanup
		}
		if err := s.validateRequiredHoldLocked(requireHoldID); err != nil {
			return err
		}
		remaining := deadline.Sub(now)
		if remaining <= 0 {
			return s.executionError(ctx)
		}
		stepWait := remaining
		if nextExpiry, ok := s.earliestActiveHoldExpiryLocked(); ok {
			untilExpiry := nextExpiry.Sub(now)
			if untilExpiry <= 0 {
				continue
			}
			if untilExpiry < stepWait {
				stepWait = untilExpiry
			}
		}
		timer := time.NewTimer(stepWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-s.ctx.Done():
			timer.Stop()
			return s.executionError(ctx)
		case <-interruptCh:
			timer.Stop()
			if err := s.executionError(ctx); err != nil {
				return err
			}
			return ErrInterrupted
		case <-timer.C:
		}
	}
}

func (s *Session) executeClick(ctx context.Context, action ClickAction, startGen uint64, interruptCh <-chan struct{}) (returnErr error) {
	if err := s.checkInterrupted(startGen); err != nil {
		return err
	}
	if err := s.executionError(ctx); err != nil {
		return err
	}
	moved := false
	if clickCompletePoint(action) {
		if err := s.doBackendMutation(ctx, func() error {
			return s.driver.MoveImmediate(*action.X, *action.Y, *action.DisplayID)
		}); err != nil {
			return ambiguousMutationError(err)
		}
		moved = true
		if err := s.checkInterrupted(startGen); err != nil {
			return errors.Join(errPartialAction, err)
		}
		if err := s.executionError(ctx); err != nil {
			return errors.Join(errPartialAction, err)
		}
	}
	if action.DwellMillis == 0 {
		err := s.clickMutationError(
			action.Button,
			s.doBackendMutation(ctx, func() error {
				return s.driver.ClickImmediate(action.Button, action.Double)
			}),
		)
		if err != nil && moved {
			return errors.Join(errPartialAction, err)
		}
		return err
	}

	clicks := 1
	if action.Double {
		clicks = 2
	}
	dwell := time.Duration(action.DwellMillis) * time.Millisecond
	interClickGap := min(dwell, 50*time.Millisecond)
	for i := 0; i < clicks; i++ {
		if i > 0 {
			if err := s.waitForExecution(ctx, interClickGap, "", startGen, interruptCh); err != nil {
				return errors.Join(errPartialAction, err)
			}
		}
		pressed, err := s.pressMouse(ctx, action.Button)
		if err != nil {
			if inputDownKnownNotApplied(err) && !moved && i == 0 {
				return err
			}
			return errors.Join(errPartialAction, err, s.releasePressedInput(pressed))
		}
		waitErr := s.waitForExecution(ctx, dwell, "", startGen, interruptCh)
		releaseErr := s.releasePressedInput(pressed)
		if waitErr != nil || releaseErr != nil {
			return errors.Join(errPartialAction, waitErr, releaseErr)
		}
	}
	return nil
}

func (s *Session) executeMoveRelative(ctx context.Context, action MoveRelativeAction, recheckFocus bool, startGen uint64, interruptCh <-chan struct{}) error {
	if err := s.executionError(ctx); err != nil {
		return err
	}
	if recheckFocus {
		if err := s.verifyActiveFocusGate(ctx, action.TargetAppID); err != nil {
			return err
		}
		if err := s.executionError(ctx); err != nil {
			return err
		}
	}
	steps := relativeMoveSteps(action, s.policy.MaxRelativeSteps)
	interval := time.Duration(0)
	if steps > 1 && action.DurationMillis > 0 {
		interval = time.Duration(action.DurationMillis) * time.Millisecond / time.Duration(steps-1)
	}
	prevX, prevY := 0, 0
	dispatched := false
	for step := 1; step <= steps; step++ {
		var err error
		if step == 1 {
			if err = s.checkInterrupted(startGen); err == nil {
				err = s.executionError(ctx)
			}
		} else {
			err = s.waitForExecution(ctx, interval, action.RequireHoldID, startGen, interruptCh)
		}
		if err != nil {
			if !dispatched {
				return err
			}
			return errors.Join(errPartialAction, err)
		}
		if err := s.validateRequiredHoldLocked(action.RequireHoldID); err != nil {
			if !dispatched {
				return err
			}
			return errors.Join(errPartialAction, err)
		}
		targetX := interpolateRelativeOffset(action.DX, step, steps)
		targetY := interpolateRelativeOffset(action.DY, step, steps)
		stepDX := targetX - prevX
		stepDY := targetY - prevY
		prevX, prevY = targetX, targetY
		if stepDX == 0 && stepDY == 0 {
			continue
		}
		if err := s.doBackendMutation(ctx, func() error {
			return s.driver.MoveRelativeImmediate(stepDX, stepDY)
		}); err != nil {
			if !dispatched && (errors.Is(err, robotgo.ErrNotSupported) || errors.Is(err, robotgo.ErrInputNotApplied)) {
				return err
			}
			return errors.Join(errPartialAction, err)
		}
		dispatched = true
	}
	return nil
}

func (s *Session) executeScroll(ctx context.Context, action ScrollAction) error {
	target := MoveAction{X: action.TargetX, Y: action.TargetY, DisplayID: action.DisplayID}
	if err := s.executionError(ctx); err != nil {
		return err
	}
	if err := s.doBackendMutation(ctx, func() error {
		return s.driver.MoveImmediate(target.X, target.Y, target.DisplayID)
	}); err != nil {
		return errors.Join(errPartialAction, err)
	}
	for event := uint32(0); event < action.Events; event++ {
		if err := s.executionError(ctx); err != nil {
			return errors.Join(errPartialAction, err)
		}
		if err := s.doBackendMutation(ctx, func() error {
			return s.driver.ScrollImmediate(action.DeltaX, action.DeltaY)
		}); err != nil {
			return errors.Join(errPartialAction, err)
		}
	}
	return nil
}

func (s *Session) executeDrag(ctx context.Context, action DragAction, startGen uint64, interruptCh <-chan struct{}) (returnErr error) {
	start := MoveAction{X: action.StartX, Y: action.StartY, DisplayID: action.DisplayID}
	if err := s.checkInterrupted(startGen); err != nil {
		return err
	}
	if err := s.executionError(ctx); err != nil {
		return err
	}
	if err := s.doBackendMutation(ctx, func() error {
		return s.driver.MoveImmediate(start.X, start.Y, start.DisplayID)
	}); err != nil {
		return errors.Join(errPartialAction, err)
	}
	if err := s.checkInterrupted(startGen); err != nil {
		return errors.Join(errPartialAction, err)
	}
	if err := s.executionError(ctx); err != nil {
		return errors.Join(errPartialAction, err)
	}
	pressed, err := s.pressMouse(ctx, action.Button)
	if err != nil {
		return errors.Join(errPartialAction, err, s.releasePressedInput(pressed))
	}
	defer func() {
		if cleanupErr := s.releasePressedInput(pressed); cleanupErr != nil {
			returnErr = errors.Join(errPartialAction, returnErr, cleanupErr)
		}
	}()

	steps := dragInterpolationSteps(action)
	interval := time.Duration(action.DurationMillis) * time.Millisecond / time.Duration(steps)
	for step := 1; step <= steps; step++ {
		if err := s.waitForExecution(ctx, interval, "", startGen, interruptCh); err != nil {
			return errors.Join(errPartialAction, err)
		}
		x := interpolateCoordinate(action.StartX, action.EndX, step, steps)
		y := interpolateCoordinate(action.StartY, action.EndY, step, steps)
		if err := s.doBackendMutation(ctx, func() error {
			return s.driver.MoveImmediate(x, y, action.DisplayID)
		}); err != nil {
			return errors.Join(errPartialAction, err)
		}
	}
	return nil
}

func dragInterpolationSteps(action DragAction) int {
	distanceSteps := dragDistance(action)
	if distanceSteps == 0 {
		return 1
	}
	if distanceSteps > maxDragInterpolationSteps {
		return maxDragInterpolationSteps
	}
	return int(distanceSteps)
}

func interpolateCoordinate(start, end, step, steps int) int {
	if step >= steps {
		return end
	}
	if end >= start {
		return start + (end-start)*step/steps
	}
	return start - (start-end)*step/steps
}

func (s *Session) executeKeyChord(ctx context.Context, action KeyChordAction, recheckFocus bool, startGen uint64, interruptCh <-chan struct{}) (returnErr error) {
	if err := s.checkInterrupted(startGen); err != nil {
		return err
	}
	if err := s.executionError(ctx); err != nil {
		return err
	}
	if recheckFocus || action.TargetPID > 0 {
		if err := s.validateActiveWindow(ctx, action); err != nil {
			return err
		}
		if err := s.checkInterrupted(startGen); err != nil {
			return err
		}
		if err := s.executionError(ctx); err != nil {
			return err
		}
	}
	repeat := max(uint32(1), action.Repeat)
	dwell := time.Duration(action.DwellMillis) * time.Millisecond
	repeatInterval := time.Duration(action.RepeatIntervalMillis) * time.Millisecond
	dispatched := false
	for index := uint32(0); index < repeat; index++ {
		if index > 0 {
			if err := s.waitForExecution(ctx, repeatInterval, "", startGen, interruptCh); err != nil {
				return errors.Join(errPartialAction, err)
			}
		}
		pressed, err := s.pressKey(ctx, action.Key, action.Modifiers, action.TargetPID)
		if err != nil {
			if !dispatched && (errors.Is(err, robotgo.ErrInputNotApplied) ||
				errors.Is(err, robotgo.ErrInputOwnership)) {
				return err
			}
			return errors.Join(errPartialAction, err, s.releasePressedInput(pressed))
		}
		dispatched = true
		var waitErr error
		if dwell > 0 {
			waitErr = s.waitForExecution(ctx, dwell, "", startGen, interruptCh)
		} else {
			waitErr = s.executionError(ctx)
		}
		releaseErr := s.releasePressedInput(pressed)
		if waitErr != nil || releaseErr != nil {
			return errors.Join(errPartialAction, waitErr, releaseErr)
		}
	}
	return nil
}

func (s *Session) validateActiveWindow(ctx context.Context, action KeyChordAction) error {
	return s.verifyFocusGate(ctx, action.TargetPID)
}

func (s *Session) executeActivate(ctx context.Context, action ActivateWindowAction) error {
	handle, err := s.resolveValidatedWindow(ctx, action)
	if err != nil {
		return err
	}
	if err := s.executionError(ctx); err != nil {
		return err
	}
	return ambiguousMutationError(s.doBackendMutation(ctx, func() error {
		return s.driver.ActivateWindow(handle, WindowTargetHandle)
	}))
}

func (s *Session) validateWindowIdentity(ctx context.Context, action ActivateWindowAction) error {
	_, err := s.resolveValidatedWindow(ctx, action)
	return err
}

func (s *Session) resolveValidatedWindow(ctx context.Context, action ActivateWindowAction) (int, error) {
	identity := windowTargetIdentity{target: action.Target, kind: action.Kind}
	target := s.policy.allowWindow[identity]
	handle, err := doBackendReadValue(s, ctx, func() (int, error) {
		return s.driver.ResolveWindow(action.Target, action.Kind)
	})
	if err != nil {
		return 0, err
	}
	title, err := doBackendReadValue(s, ctx, func() (string, error) {
		return s.driver.WindowTitle(handle, WindowTargetHandle)
	})
	if err != nil {
		return 0, err
	}
	if !target.matchesTitle(title) {
		return 0, ErrStaleTarget
	}
	return handle, nil
}

func (s *Session) pressMouse(ctx context.Context, button MouseButton) (pressedInput, error) {
	pressed := pressedInput{button: button}
	s.pressedInputs = append(s.pressedInputs, pressed)
	err := s.doBackendMutation(ctx, func() error {
		return s.driver.ToggleMouse(button, true)
	})
	if inputDownKnownNotApplied(err) {
		s.pressedInputs = s.pressedInputs[:len(s.pressedInputs)-1]
		return pressedInput{}, err
	}
	return pressed, err
}

func (s *Session) pressKey(
	ctx context.Context,
	key string,
	modifiers []KeyModifier,
	targetPID int,
) (pressedInput, error) {
	ownedModifiers := append([]KeyModifier(nil), modifiers...)
	pressed := pressedInput{
		key: key, modifiers: ownedModifiers, targetPID: targetPID, keyboard: true,
	}
	s.pressedInputs = append(s.pressedInputs, pressed)
	err := s.doBackendMutation(ctx, func() error {
		return s.driver.ToggleKeyImmediate(key, ownedModifiers, targetPID, true)
	})
	if inputDownKnownNotApplied(err) {
		s.pressedInputs = s.pressedInputs[:len(s.pressedInputs)-1]
		return pressedInput{}, err
	}
	return pressed, err
}

func inputDownKnownNotApplied(err error) bool {
	return errors.Is(err, robotgo.ErrInputNotApplied) ||
		errors.Is(err, robotgo.ErrInputOwnership) ||
		errors.Is(err, errWorkerNotDispatched)
}

func (s *Session) releasePressedInput(pressed pressedInput) error {
	index := s.pressedInputIndex(pressed)
	if index < 0 {
		return nil
	}
	err := s.doBackendCleanup(func() error {
		if pressed.keyboard {
			return s.driver.ToggleKeyImmediate(
				pressed.key,
				pressed.modifiers,
				pressed.targetPID,
				false,
			)
		}
		return s.driver.ToggleMouse(pressed.button, false)
	})
	if err != nil {
		if errors.Is(err, robotgo.ErrInputOwnership) {
			s.pressedInputs = append(s.pressedInputs[:index], s.pressedInputs[index+1:]...)
			if len(s.pressedInputs) == 0 {
				s.inputTainted = false
			}
			return nil
		}
		s.inputTainted = true
		return errors.Join(ErrInputCleanup, err)
	}
	s.pressedInputs = append(s.pressedInputs[:index], s.pressedInputs[index+1:]...)
	if len(s.pressedInputs) == 0 {
		s.inputTainted = false
	}
	return nil
}

func (s *Session) pressedInputIndex(pressed pressedInput) int {
	for index := len(s.pressedInputs) - 1; index >= 0; index-- {
		candidate := s.pressedInputs[index]
		if candidate.keyboard != pressed.keyboard ||
			candidate.button != pressed.button ||
			candidate.key != pressed.key ||
			candidate.targetPID != pressed.targetPID ||
			!sameModifiers(candidate.modifiers, pressed.modifiers) {
			continue
		}
		return index
	}
	return -1
}

func sameModifiers(left, right []KeyModifier) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (s *Session) releaseAllInputs() error {
	var releaseErr error
	for i := len(s.pressedInputs) - 1; i >= 0; i-- {
		pressed := s.pressedInputs[i]
		releaseErr = errors.Join(releaseErr, s.releasePressedInput(pressed))
	}
	return releaseErr
}
