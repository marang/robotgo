//go:build linux

package x11input

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jezek/xgb/xproto"
)

const (
	x11DoubleClickGap     = 200 * time.Millisecond
	x11MaximumSmoothDelay = 10_000
	x11MaximumScrollSteps = 1_000
	x11RelativeMotion     = 1
)

const (
	ButtonLeft       Button = 1
	ButtonMiddle     Button = 2
	ButtonRight      Button = 3
	ButtonWheelUp    Button = 4
	ButtonWheelDown  Button = 5
	ButtonWheelLeft  Button = 6
	ButtonWheelRight Button = 7

	x11ButtonLeft       = ButtonLeft
	x11ButtonMiddle     = ButtonMiddle
	x11ButtonRight      = ButtonRight
	x11ButtonWheelUp    = ButtonWheelUp
	x11ButtonWheelDown  = ButtonWheelDown
	x11ButtonWheelLeft  = ButtonWheelLeft
	x11ButtonWheelRight = ButtonWheelRight
)

// Button is an X11 core pointer-button number.
type Button = byte

func (backend *Backend) MouseReady() error {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	if _, err := backend.pointerStateLocked(); err != nil {
		return backend.failLocked("query pointer", err)
	}
	return nil
}

func x11Coordinate(value int) (int16, error) {
	if value < math.MinInt16 || value > math.MaxInt16 {
		return 0, fmt.Errorf("robotgo: X11 coordinate %d is outside [%d,%d]", value, math.MinInt16, math.MaxInt16)
	}
	return int16(value), nil
}

func x11Coordinates(x, y int) (int16, int16, error) {
	xCoordinate, err := x11Coordinate(x)
	if err != nil {
		return 0, 0, err
	}
	yCoordinate, err := x11Coordinate(y)
	if err != nil {
		return 0, 0, err
	}
	return xCoordinate, yCoordinate, nil
}

func (backend *Backend) sendButtonLocked(button byte, down bool) error {
	eventType := byte(xproto.ButtonRelease)
	if down {
		eventType = byte(xproto.ButtonPress)
	}
	if err := backend.conn.FakeInput(eventType, button, backend.root, 0, 0); err != nil {
		return errors.Join(errX11Connection, err)
	}
	return nil
}

func (backend *Backend) sendButtonPulseLocked(button byte, holdDelay time.Duration) (bool, error) {
	sequencer, ok := backend.conn.(fakeInputSequencer)
	if !ok {
		return false, nil
	}
	err := sequencer.FakeInputSequence([]fakeInputStep{
		{
			eventType:  byte(xproto.ButtonPress),
			detail:     button,
			root:       backend.root,
			delayAfter: holdDelay,
		},
		{
			eventType: byte(xproto.ButtonRelease),
			detail:    button,
			root:      backend.root,
		},
	})
	if err != nil {
		return true, errors.Join(errX11Connection, err)
	}
	return true, nil
}

func x11ButtonMask(button byte) uint16 {
	switch button {
	case x11ButtonLeft:
		return xproto.ButtonMask1
	case x11ButtonMiddle:
		return xproto.ButtonMask2
	case x11ButtonRight:
		return xproto.ButtonMask3
	case x11ButtonWheelUp:
		return xproto.ButtonMask4
	case x11ButtonWheelDown:
		return xproto.ButtonMask5
	default:
		return 0
	}
}

func x11ButtonStateObservable(button byte) bool {
	return x11ButtonMask(button) != 0
}

// Preserve the legacy error text; checked adapters can also match ownership.
type x11ButtonOwnershipError string

func (e x11ButtonOwnershipError) Error() string     { return string(e) }
func (e x11ButtonOwnershipError) Is(err error) bool { return err == ErrOwnership }

func (backend *Backend) acquireButtonLocked(button byte, pointerMask uint16) error {
	if backend.checkedPhysical == button {
		if err := backend.checkButtonAvailableLocked(button); err != nil {
			return err
		}
	}
	if _, held := backend.buttons[button]; held {
		return x11ButtonOwnershipError(fmt.Sprintf("robotgo: X11 button %d is already held by this RobotGo backend", button))
	}
	if mask := x11ButtonMask(button); mask != 0 && pointerMask&mask != 0 {
		return x11ButtonOwnershipError(fmt.Sprintf("robotgo: X11 button %d is already held; refusing to alter foreign input state", button))
	}
	if err := backend.sendButtonLocked(button, true); err != nil {
		return err
	}
	if backend.buttons == nil {
		backend.buttons = make(map[byte]struct{})
	}
	backend.buttons[button] = struct{}{}
	if backend.checkedPhysical == button {
		if backend.checkedHolds == nil {
			backend.checkedHolds = make(map[byte]bool)
		}
		backend.checkedHolds[button] = true
	}
	backend.buttonOrder = append(backend.buttonOrder, button)
	return nil
}

func (backend *Backend) releaseOwnedButtonLocked(button byte) error {
	if _, held := backend.buttons[button]; !held {
		return fmt.Errorf("robotgo: X11 button %d is not held by this RobotGo backend", button)
	}
	if backend.checkedHolds[button] {
		s, err := backend.conn.checkedButton(backend.root, button)
		if err != nil {
			return errors.Join(errX11Connection, err)
		}
		if !s.Identity || !s.Down {
			delete(backend.checkedHolds, button)
			delete(backend.buttons, button)
			backend.buttonOrder = removeX11Button(backend.buttonOrder, button)
			return fmt.Errorf("%w: checked X11 button %d no longer held on its original mapping", ErrOwnership, button)
		}
	}
	if err := backend.sendButtonLocked(button, false); err != nil {
		return err
	}
	delete(backend.buttons, button)
	delete(backend.checkedHolds, button)
	backend.buttonOrder = removeX11Button(backend.buttonOrder, button)
	return nil
}

func removeX11Button(buttons []byte, button byte) []byte {
	for index := len(buttons) - 1; index >= 0; index-- {
		if buttons[index] != button {
			continue
		}
		copy(buttons[index:], buttons[index+1:])
		buttons[len(buttons)-1] = 0
		return buttons[:len(buttons)-1]
	}
	return buttons
}

func (backend *Backend) moveLocked(x, y int) error {
	xCoordinate, yCoordinate, err := x11Coordinates(x, y)
	if err != nil {
		return err
	}
	if err := backend.conn.FakeInput(
		byte(xproto.MotionNotify), 0, backend.root, xCoordinate, yCoordinate,
	); err != nil {
		return errors.Join(errX11Connection, err)
	}
	return nil
}

func (backend *Backend) moveRelativeLocked(x, y int) error {
	xDelta, yDelta, err := x11Coordinates(x, y)
	if err != nil {
		return err
	}
	if err := backend.conn.FakeInput(
		byte(xproto.MotionNotify), x11RelativeMotion, xproto.Window(0), xDelta, yDelta,
	); err != nil {
		return errors.Join(errX11Connection, err)
	}
	return nil
}

func (backend *Backend) MoveAbsolute(x, y int, _ []int) error {
	if _, _, err := x11Coordinates(x, y); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	if err := backend.moveLocked(x, y); err != nil {
		return backend.failLocked("move pointer", err)
	}
	return nil
}

func (backend *Backend) pointerStateLocked() (PointerState, error) {
	reply, err := backend.conn.QueryPointer(backend.root)
	if err != nil {
		return PointerState{}, errors.Join(errX11Connection, err)
	}
	return reply, nil
}

func (backend *Backend) pointerLocationLocked() (int, int, error) {
	reply, err := backend.pointerStateLocked()
	if err != nil {
		return 0, 0, err
	}
	return int(reply.RootX), int(reply.RootY), nil
}

func (backend *Backend) MoveRelative(x, y int) error {
	if _, _, err := x11Coordinates(x, y); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	if err := backend.moveRelativeLocked(x, y); err != nil {
		return backend.failLocked("move pointer relatively", err)
	}
	return nil
}

type x11SmoothMovePlan struct {
	relative         bool
	startX, startY   int
	targetX, targetY int
	steps            int
	delay            time.Duration
}

func validateX11SmoothMove(x, y int, lowDelay, highDelay float64) error {
	if !validSmoothDelayRange(lowDelay, highDelay) || highDelay > x11MaximumSmoothDelay {
		return fmt.Errorf("robotgo: invalid X11 smooth-move delay range %g..%g ms", lowDelay, highDelay)
	}
	if _, _, err := x11Coordinates(x, y); err != nil {
		return err
	}
	return nil
}

func validSmoothDelayRange(lowDelay, highDelay float64) bool {
	return !math.IsNaN(lowDelay) && !math.IsNaN(highDelay) &&
		!math.IsInf(lowDelay, 0) && !math.IsInf(highDelay, 0) &&
		lowDelay >= 0 && highDelay >= lowDelay
}

func (backend *Backend) planSmoothMoveLocked(x, y int, relative bool, lowDelay, highDelay float64) (x11SmoothMovePlan, error) {
	plan := x11SmoothMovePlan{relative: relative, targetX: x, targetY: y}
	if !relative {
		startX, startY, err := backend.pointerLocationLocked()
		if err != nil {
			return x11SmoothMovePlan{}, err
		}
		plan.startX, plan.startY = startX, startY
	}
	return completeX11SmoothPlan(plan, lowDelay, highDelay), nil
}

func completeX11SmoothPlan(plan x11SmoothMovePlan, lowDelay, highDelay float64) x11SmoothMovePlan {
	distance := math.Hypot(float64(plan.targetX-plan.startX), float64(plan.targetY-plan.startY))
	steps := int(math.Ceil(distance / 8))
	if steps < 1 {
		steps = 1
	}
	if steps > 240 {
		steps = 240
	}
	plan.steps = steps
	plan.delay = time.Duration((lowDelay + highDelay) / 2 * float64(time.Millisecond))
	return plan
}

func (backend *Backend) executeSmoothMoveLocked(plan x11SmoothMovePlan) error {
	lastX, lastY := plan.startX, plan.startY
	for step := 1; step <= plan.steps; step++ {
		progress := float64(step) / float64(plan.steps)
		if progress < 0.5 {
			progress = 4 * progress * progress * progress
		} else {
			inverse := -2*progress + 2
			progress = 1 - inverse*inverse*inverse/2
		}
		currentX := int(math.Round(float64(plan.startX) + float64(plan.targetX-plan.startX)*progress))
		currentY := int(math.Round(float64(plan.startY) + float64(plan.targetY-plan.startY)*progress))
		if currentX == lastX && currentY == lastY && step != plan.steps {
			continue
		}
		var err error
		if plan.relative {
			err = backend.moveRelativeLocked(currentX-lastX, currentY-lastY)
		} else {
			err = backend.moveLocked(currentX, currentY)
		}
		if err != nil {
			return err
		}
		lastX, lastY = currentX, currentY
		if plan.delay > 0 && step != plan.steps {
			backend.config.Sleep(plan.delay)
		}
	}
	return nil
}

func (backend *Backend) MoveSmooth(x, y int, relative bool, lowDelay, highDelay float64) error {
	if err := validateX11SmoothMove(x, y, lowDelay, highDelay); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	plan, err := backend.planSmoothMoveLocked(x, y, relative, lowDelay, highDelay)
	if err != nil {
		return backend.failLocked("plan smooth pointer move", err)
	}
	if err := backend.executeSmoothMoveLocked(plan); err != nil {
		return backend.failLocked("move pointer smoothly", err)
	}
	return nil
}

// Use current geometry from this connection, not the setup-time screen size.
// The X server otherwise accepts and clips off-screen coordinates.
func (backend *Backend) checkPointerTargetLocked(x, y int) error {
	if _, _, err := x11Coordinates(x, y); err != nil {
		return err
	}
	width, height, err := backend.conn.RootSize(backend.root)
	if err != nil {
		return err
	}
	if x < 0 || y < 0 || x >= int(width) || y >= int(height) {
		return fmt.Errorf("robotgo: X11 pointer target (%d,%d) outside selected root (%dx%d)", x, y, width, height)
	}
	return nil
}

func (backend *Backend) checkedPointerOriginLocked() (PointerState, error) {
	origin, err := backend.pointerStateLocked()
	if err != nil {
		return PointerState{}, err
	}
	if origin.OtherScreen {
		return PointerState{}, fmt.Errorf("%w: pointer is on a different X11 screen", ErrUnsupported)
	}
	return origin, nil
}

// MoveSmoothChecked validates before the first event and observes the final
// point on the same connection. No geometry change or pointer grab may turn a
// clipped move into apparent success. Legacy callers keep submission semantics.
func (backend *Backend) MoveSmoothChecked(x, y int, relative bool, lowDelay, highDelay float64) error {
	if err := validateX11SmoothMove(x, y, lowDelay, highDelay); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return backend.withPointerOwnershipLocked(0, func(target *Backend) error {
		return target.moveSmoothCheckedLocked(x, y, relative, lowDelay, highDelay)
	})
}

func (backend *Backend) moveSmoothCheckedLocked(x, y int, relative bool, lowDelay, highDelay float64) error {
	if err := backend.openLocked(); err != nil {
		return err
	}
	origin, err := backend.checkedPointerOriginLocked()
	if err != nil {
		return err
	}
	plan := x11SmoothMovePlan{relative: relative, targetX: x, targetY: y}
	endX, endY := x, y
	if relative {
		endX += int(origin.RootX)
		endY += int(origin.RootY)
	} else {
		plan.startX, plan.startY = int(origin.RootX), int(origin.RootY)
	}
	if err := backend.checkPointerTargetLocked(endX, endY); err != nil {
		return err
	}
	if err := backend.executeSmoothMoveLocked(completeX11SmoothPlan(plan, lowDelay, highDelay)); err != nil {
		return err
	}
	end, err := backend.pointerStateLocked()
	if err != nil {
		return err
	}
	if end.OtherScreen || int(end.RootX) != endX || int(end.RootY) != endY {
		return errors.New("robotgo: X11 smooth pointer did not reach the requested endpoint")
	}
	return nil
}

// Drag holds the backend lease across acquisition, movement and release.
func (backend *Backend) Drag(x, y int, button Button) error {
	if _, _, err := x11Coordinates(x, y); err != nil {
		return err
	}
	if !x11ButtonStateObservable(button) {
		return fmt.Errorf("%w: X11 cannot observe button %d", ErrUnsupported, button)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return backend.withPointerOwnershipLocked(button, func(target *Backend) error { return target.dragLocked(x, y, button) })
}

// Recovering a failed X11 connection releases all input owned by its guardian.
// If there are unrelated holds, use a separate short-lived connection so even
// a transport/ungrab failure during this transaction cannot release an earlier hold.
func (backend *Backend) withPointerOwnershipLocked(button Button, perform func(*Backend) error) error {
	if backend.cleanupPending {
		return errors.New("robotgo: previous X11 cleanup is incomplete; retry CloseMainDisplayE")
	}
	if _, held := backend.buttons[button]; held {
		return fmt.Errorf("%w: X11 button %d already held", ErrOwnership, button)
	}
	if len(backend.buttons) == 0 && len(backend.keyRefs) == 0 && len(backend.scratchByKeysym) == 0 {
		backend.checkedPhysical = button
		defer func() { backend.checkedPhysical = 0 }()
		return perform(backend)
	}
	isolated := New(backend.config)
	isolated.checkedPhysical = button
	err := perform(isolated)
	return errors.Join(err, isolated.closeLocked())
}

func (backend *Backend) dragLocked(x, y int, button Button) error {
	if err := backend.openLocked(); err != nil {
		return err
	}
	if err := backend.checkPointerTargetLocked(x, y); err != nil {
		return err
	}
	if _, err := backend.checkedPointerOriginLocked(); err != nil {
		return err
	}
	if err := backend.acquireButtonTransactionLocked(button); err != nil {
		if errors.Is(err, errX11Connection) {
			return backend.failLocked("acquire drag button", err)
		}
		return err
	}
	moveErr := backend.moveLocked(x, y)
	upErr := backend.finishCheckedDragLocked(button, x, y)
	if err := errors.Join(moveErr, upErr); err != nil {
		return backend.failLocked("drag pointer", err)
	}
	return nil
}

// Check the endpoint immediately before release under the same short server
// grab. Confinement, a changed screen, or a failed observation must not skip
// the release; preserve both errors if that also fails.
func (backend *Backend) finishCheckedDragLocked(button byte, x, y int) error {
	return backend.withServerGrabLocked(func() error {
		end, endpointErr := backend.pointerStateLocked()
		if endpointErr == nil && (end.OtherScreen || int(end.RootX) != x || int(end.RootY) != y) {
			endpointErr = errors.New("robotgo: X11 drag pointer did not reach the requested endpoint")
		}
		return errors.Join(endpointErr, backend.releaseOwnedButtonLocked(button))
	})
}

func (backend *Backend) DragSmooth(x, y int, lowDelay, highDelay float64) error {
	if err := validateX11SmoothMove(x, y, lowDelay, highDelay); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return backend.dragSmoothLocked(x, y, lowDelay, highDelay, false)
}

// DragSmoothChecked also protects pre-existing holds during connection recovery.
func (backend *Backend) DragSmoothChecked(x, y int, lowDelay, highDelay float64) error {
	if err := validateX11SmoothMove(x, y, lowDelay, highDelay); err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return backend.withPointerOwnershipLocked(x11ButtonLeft, func(target *Backend) error { return target.dragSmoothLocked(x, y, lowDelay, highDelay, true) })
}

func (backend *Backend) dragSmoothLocked(x, y int, lowDelay, highDelay float64, checked bool) error {
	if err := backend.openLocked(); err != nil {
		return err
	}
	var plan x11SmoothMovePlan
	if checked {
		if err := backend.checkPointerTargetLocked(x, y); err != nil {
			return err
		}
		origin, err := backend.checkedPointerOriginLocked()
		if err != nil {
			return err
		}
		plan = completeX11SmoothPlan(x11SmoothMovePlan{startX: int(origin.RootX), startY: int(origin.RootY), targetX: x, targetY: y}, lowDelay, highDelay)
	} else {
		var err error
		plan, err = backend.planSmoothMoveLocked(x, y, false, lowDelay, highDelay)
		if err != nil {
			return backend.failLocked("plan smooth pointer drag", err)
		}
	}
	downErr := backend.acquireButtonTransactionLocked(x11ButtonLeft)
	if downErr != nil && !errors.Is(downErr, errX11Connection) {
		return downErr
	}
	if downErr == nil {
		backend.config.Sleep(50 * time.Millisecond)
	}
	moveErr := downErr
	if downErr == nil {
		moveErr = backend.executeSmoothMoveLocked(plan)
	}
	var upErr error
	if downErr == nil {
		if checked {
			upErr = backend.finishCheckedDragLocked(x11ButtonLeft, x, y)
		} else {
			upErr = backend.releaseButtonTransactionLocked(x11ButtonLeft)
		}
	}
	eventErr := errors.Join(moveErr, upErr)
	if eventErr != nil {
		return backend.failLocked("drag pointer smoothly", eventErr)
	}
	return nil
}

func (backend *Backend) Location() (int, int, error) {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return 0, 0, err
	}
	x, y, err := backend.pointerLocationLocked()
	if err != nil {
		return 0, 0, backend.failLocked("query pointer location", err)
	}
	return x, y, nil
}

func (backend *Backend) Click(button Button, double bool) error {
	if !x11ButtonStateObservable(button) {
		return fmt.Errorf("%w: Pure-Go X11 cannot safely click button %d because core X11 exposes state only for buttons 1-5", ErrUnsupported, button)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	clicks := 1
	if double {
		clicks = 2
	}
	var eventErr error
	for click := 0; click < clicks; click++ {
		clickErr := backend.clickButtonTransactionLocked(button)
		eventErr = errors.Join(eventErr, clickErr)
		if clickErr != nil {
			break
		}
		if click+1 < clicks {
			backend.config.Sleep(x11DoubleClickGap)
		}
	}
	if eventErr != nil {
		if !errors.Is(eventErr, errX11Connection) {
			return eventErr
		}
		return backend.failLocked("click pointer", eventErr)
	}
	return nil
}

func (backend *Backend) Toggle(button Button, down bool) error {
	if !x11ButtonStateObservable(button) {
		return fmt.Errorf("%w: Pure-Go X11 cannot safely own button %d because core X11 exposes state only for buttons 1-5", ErrUnsupported, button)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	var eventErr error
	if down {
		eventErr = backend.acquireButtonTransactionLocked(button)
	} else {
		eventErr = backend.releaseButtonTransactionLocked(button)
	}
	if eventErr != nil {
		if !errors.Is(eventErr, errX11Connection) {
			return eventErr
		}
		return backend.failLocked("toggle pointer button", eventErr)
	}
	return nil
}

func x11ScrollSteps(value int) (uint64, error) {
	var steps uint64
	if value < 0 {
		steps = uint64(-(value + 1)) + 1
	} else {
		steps = uint64(value)
	}
	if steps > x11MaximumScrollSteps {
		return 0, fmt.Errorf("robotgo: Pure-Go X11 scroll magnitude %d exceeds the per-axis limit %d", steps, x11MaximumScrollSteps)
	}
	return steps, nil
}

func (backend *Backend) scrollWheelLocked(button byte, count uint64) error {
	for step := uint64(0); step < count; step++ {
		if err := backend.pulseButtonTransactionLocked(button); err != nil {
			return err
		}
	}
	return nil
}

func (backend *Backend) pulseButtonTransactionLocked(button byte) error {
	return backend.withServerGrabLocked(func() error {
		if backend.checkedPhysical == button {
			if err := backend.checkButtonAvailableLocked(button); err != nil {
				return err
			}
		}
		pointer, err := backend.pointerStateLocked()
		if err != nil {
			return err
		}
		if _, held := backend.buttons[button]; held {
			return fmt.Errorf("robotgo: X11 button %d is already held by this RobotGo backend", button)
		}
		if mask := x11ButtonMask(button); mask != 0 && pointer.Mask&mask != 0 {
			return fmt.Errorf("robotgo: X11 button %d is already held; refusing to alter foreign input state", button)
		}
		if sequenced, sequenceErr := backend.sendButtonPulseLocked(button, 0); sequenced {
			return sequenceErr
		}
		if err := backend.acquireButtonLocked(button, pointer.Mask); err != nil {
			return err
		}
		return backend.releaseOwnedButtonLocked(button)
	})
}

func (backend *Backend) Scroll(x, y int) error {
	if x != 0 {
		return fmt.Errorf("%w: Pure-Go X11 cannot safely scroll horizontally because core X11 does not expose buttons 6-7 state", ErrUnsupported)
	}
	ySteps, err := x11ScrollSteps(y)
	if err != nil {
		return err
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if err := backend.openLocked(); err != nil {
		return err
	}
	if y != 0 {
		button := x11ButtonWheelUp
		if y < 0 {
			button = x11ButtonWheelDown
		}
		if err := backend.scrollWheelLocked(button, ySteps); err != nil {
			if errors.Is(err, errX11Connection) {
				return backend.failLocked("scroll pointer vertically", err)
			}
			return err
		}
	}
	return nil
}

func (backend *Backend) acquireButtonTransactionLocked(button byte) error {
	return backend.withServerGrabLocked(func() error {
		pointer, err := backend.pointerStateLocked()
		if err != nil {
			return err
		}
		return backend.acquireButtonLocked(button, pointer.Mask)
	})
}

func (backend *Backend) releaseButtonTransactionLocked(button byte) error {
	return backend.withServerGrabLocked(func() error {
		return backend.releaseOwnedButtonLocked(button)
	})
}

func (backend *Backend) clickButtonTransactionLocked(button byte) error {
	return backend.clickButtonAtLocked(button, nil)
}

func (backend *Backend) clickButtonAtLocked(button byte, verify func(PointerState) error) error {
	return backend.withServerGrabLocked(func() error {
		pointer, err := backend.pointerStateLocked()
		if err != nil {
			return err
		}
		if verify != nil {
			if err := verify(pointer); err != nil {
				return err
			}
		}
		if _, held := backend.buttons[button]; held {
			return fmt.Errorf("robotgo: X11 button %d is already held by this RobotGo backend", button)
		}
		if mask := x11ButtonMask(button); mask != 0 && pointer.Mask&mask != 0 {
			return fmt.Errorf("robotgo: X11 button %d is already held; refusing to alter foreign input state", button)
		}
		if sequenced, sequenceErr := backend.sendButtonPulseLocked(button, backend.config.KeyHoldDelay); sequenced {
			return sequenceErr
		}
		downErr := backend.acquireButtonLocked(button, pointer.Mask)
		if downErr == nil {
			backend.config.Sleep(backend.config.KeyHoldDelay)
		}
		var upErr error
		if downErr == nil {
			upErr = backend.releaseOwnedButtonLocked(button)
		}
		return errors.Join(downErr, upErr)
	})
}
