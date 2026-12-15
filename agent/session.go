package agent

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	robotgo "go.izoone.com/robotgo"
)

type inputDriver interface {
	DisplayBounds(displayID int) (displayBounds, error)
	MoveImmediate(x, y, displayID int) error
	MoveRelativeImmediate(dx, dy int) error
	ClickImmediate(button MouseButton, double bool) error
	ScrollImmediate(deltaX, deltaY int) error
	ToggleMouse(button MouseButton, down bool) error
	TypeTextImmediate(text string) error
	ToggleKeyImmediate(key string, modifiers []KeyModifier, targetPID int, down bool) error
	ResolveWindow(target int, kind WindowTargetKind) (int, error)
	WindowTitle(target int, kind WindowTargetKind) (string, error)
	ActiveWindowIdentity() (robotgo.ActiveWindowIdentity, error)
	ActivateWindow(target int, kind WindowTargetKind) error
	RuntimeCapabilities() robotgo.RuntimeCapabilities
	Capture(context.Context, CaptureRegion) (image.Image, error)
}

type robotGoDriver struct{}

func (robotGoDriver) DisplayBounds(displayID int) (displayBounds, error) {
	x, y, width, height, err := robotgo.GetDisplayBoundsE(displayID)
	return displayBounds{x: x, y: y, width: width, height: height}, err
}
func (robotGoDriver) MoveImmediate(x, y, displayID int) error {
	return robotgo.MoveImmediateE(x, y, displayID)
}
func (robotGoDriver) MoveRelativeImmediate(dx, dy int) error {
	return robotgo.MoveRelativeImmediateE(dx, dy)
}
func (robotGoDriver) ClickImmediate(button MouseButton, double bool) error {
	return robotgo.ClickImmediateE(string(button), double)
}
func (robotGoDriver) ScrollImmediate(deltaX, deltaY int) error {
	return robotgo.ScrollImmediateE(deltaX, deltaY)
}
func (robotGoDriver) ToggleMouse(button MouseButton, down bool) error {
	state := "down"
	if !down {
		state = "up"
	}
	return robotgo.Toggle(string(button), state)
}
func (robotGoDriver) TypeTextImmediate(text string) error {
	return robotgo.TypeStrImmediateE(text)
}
func (robotGoDriver) ToggleKeyImmediate(
	key string,
	modifiers []KeyModifier,
	targetPID int,
	down bool,
) error {
	args := robotGoKeyArguments(modifiers)
	if !down {
		args = append([]interface{}{"up"}, args...)
	}
	if targetPID > 0 {
		args = append(args, targetPID)
	}
	return robotgo.KeyToggleImmediate(key, args...)
}
func (robotGoDriver) ResolveWindow(target int, kind WindowTargetKind) (int, error) {
	if kind == WindowTargetHandle {
		if nativeMacOSHandleUnsupported() {
			return 0, fmt.Errorf("%w: native macOS window handles are not serializable activation targets", robotgo.ErrNotSupported)
		}
		return robotgo.ResolveWindowHandleE(target, 1)
	}
	return robotgo.ResolveWindowHandleE(target)
}
func (robotGoDriver) WindowTitle(target int, kind WindowTargetKind) (string, error) {
	if kind == WindowTargetHandle && nativeMacOSHandleUnsupported() {
		return "", fmt.Errorf("%w: native macOS window handles are not serializable activation targets", robotgo.ErrNotSupported)
	}
	return robotgo.GetTitleTargetE(target, kind == WindowTargetHandle)
}
func (robotGoDriver) ActiveWindowIdentity() (robotgo.ActiveWindowIdentity, error) {
	return robotgo.GetActiveWindowIdentityE()
}
func (robotGoDriver) ActivateWindow(target int, kind WindowTargetKind) error {
	if kind == WindowTargetHandle {
		return robotgo.ActivePid(target, 1)
	}
	return robotgo.ActivePid(target)
}
func (robotGoDriver) CloseCapture() {
	robotgo.CloseWaylandCapture()
}

type captureCloserDriver interface {
	CloseCapture()
}

func nativeMacOSHandleUnsupported() bool {
	return runtime.GOOS == "darwin" && robotgo.GetRuntimeBackendInfo().CGOEnabled
}

func robotGoKeyModifier(modifier KeyModifier) string {
	switch modifier {
	case KeyModifierControl:
		return "ctrl"
	case KeyModifierMeta:
		return "cmd"
	default:
		return string(modifier)
	}
}

func robotGoKeyArguments(modifiers []KeyModifier) []interface{} {
	args := make([]interface{}, 0, len(modifiers))
	for _, modifier := range modifiers {
		args = append(args, robotGoKeyModifier(modifier))
	}
	return args
}

// Config defines immutable session policy.
type Config struct {
	Policy                 Policy                 `json:"policy"`
	AuditSink              AuditSink              `json:"-"`
	TraceSink              TraceSink              `json:"-"`
	VisualJudgmentProvider VisualJudgmentProvider `json:"-"`
}

// Session serializes policy-gated desktop mutations. The underlying RobotGo
// input backends remain process-global, so only one agent Session may exist.
type Session struct {
	policy            Policy
	driver            inputDriver
	worker            *osThreadWorker
	catalog           OperationCatalog
	cachedDiagnostics RuntimeDiagnostics
	ctx               context.Context
	cancel            context.CancelFunc

	actionGate          chan struct{}
	dispatchMu          sync.Mutex
	auditMu             sync.Mutex
	quotaMu             sync.Mutex
	interruptMu         sync.Mutex
	interruptGen        uint64
	interruptCh         chan struct{}
	readMu              sync.Mutex
	readsClosed         bool
	readWG              sync.WaitGroup
	activeAnalyses      uint32
	used                uint64
	closeOnce           sync.Once
	closeMu             sync.Mutex
	cleanupComplete     bool
	observationMu       sync.Mutex
	observations        map[string]observationRecord
	observationOrder    []string
	leaseMu             sync.Mutex
	leases              map[[32]byte]capabilityLeaseRecord
	usedLeases          uint64
	closedLeases        bool
	policyDigest        [32]byte
	viewMu              sync.Mutex
	views               map[string]*View
	viewScaleScratch    *image.RGBA
	ringMu              sync.Mutex
	frameRing           *frameRing
	ringInitTried       bool
	ringClosed          bool
	usedObservations    uint64
	usedQueries         uint64
	auditSink           AuditSink
	auditSequence       uint64
	traceSink           TraceSink
	recorderMu          sync.Mutex
	recorder            *SemanticRecorder
	pressedInputs       []pressedInput
	inputTainted        bool
	activeHolds         map[string]*holdLeaseRecord
	holdHistory         map[string]holdLeaseState
	holdHistoryOrder    []string
	stopHoldCleanup     func() bool
	lastAction          time.Time
	lastActionCompleted time.Time
	lastUIQuery         time.Time
	lastView            time.Time
	usedViews           uint64
	lastAnalysis        time.Time
	usedAnalyses        uint64
	ocrAnalyzer         ocrAnalyzer
	ocrBackend          string
	ocrModel            string
	visualJudgment      VisualJudgmentProvider
	now                 func() time.Time
}

type pressedInput struct {
	button    MouseButton
	key       string
	modifiers []KeyModifier
	targetPID int
	keyboard  bool
}

var (
	ownerMu      sync.Mutex
	activeOwner  *Session
	actionSerial atomic.Uint64
)

// NewSession creates the single active agent session for this process. Runtime
// capability discovery is bounded and never opens a consent dialog.
func NewSession(config Config) (*Session, error) {
	policy, err := preparePolicy(config.Policy)
	if err != nil {
		return nil, err
	}
	capabilities := robotgo.GetRuntimeCapabilities()
	return newSessionWithOptions(policy, robotGoDriver{}, capabilities, config.AuditSink, config.TraceSink, config.VisualJudgmentProvider)
}

func newSession(policy Policy, driver inputDriver, capabilities robotgo.RuntimeCapabilities) (*Session, error) {
	return newSessionWithAudit(policy, driver, capabilities, nil)
}

func newSessionWithAudit(policy Policy, driver inputDriver, capabilities robotgo.RuntimeCapabilities, auditSink AuditSink) (*Session, error) {
	return newSessionWithSinks(policy, driver, capabilities, auditSink, nil)
}

func newSessionWithSinks(
	policy Policy,
	driver inputDriver,
	capabilities robotgo.RuntimeCapabilities,
	auditSink AuditSink,
	traceSink TraceSink,
) (*Session, error) {
	return newSessionWithOptions(policy, driver, capabilities, auditSink, traceSink, nil)
}

func newSessionWithOptions(
	policy Policy,
	driver inputDriver,
	capabilities robotgo.RuntimeCapabilities,
	auditSink AuditSink,
	traceSink TraceSink,
	visualProvider VisualJudgmentProvider,
) (*Session, error) {
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if policy.SessionTimeoutMillis > 0 {
		ctx, cancel = context.WithTimeout(
			context.Background(),
			time.Duration(policy.SessionTimeoutMillis)*time.Millisecond,
		)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	s := &Session{
		policy: policy, driver: driver, worker: newOSThreadWorker(),
		catalog:           buildCatalogWithOptions(policy, capabilities, traceSink != nil, visualProvider),
		cachedDiagnostics: diagnosticsFromCapabilities(capabilities),
		ctx:               ctx, cancel: cancel, actionGate: make(chan struct{}, 1),
		interruptCh:  make(chan struct{}),
		observations: make(map[string]observationRecord), views: make(map[string]*View),
		leases:         make(map[[32]byte]capabilityLeaseRecord),
		activeHolds:    make(map[string]*holdLeaseRecord),
		holdHistory:    make(map[string]holdLeaseState),
		policyDigest:   policyCapabilityDigest(policy),
		auditSink:      auditSink,
		traceSink:      traceSink,
		ocrAnalyzer:    defaultOCRAnalyzer(),
		ocrBackend:     ocrBackendName,
		ocrModel:       ocrModelName,
		visualJudgment: visualProvider,
		now:            time.Now,
	}
	s.actionGate <- struct{}{}
	ownerMu.Lock()
	defer ownerMu.Unlock()
	if activeOwner != nil {
		cancel()
		s.worker.close()
		return nil, &ActionError{Code: ErrorSessionBusy, Message: "another agent session is already active", cause: ErrSessionBusy}
	}
	activeOwner = s
	s.stopHoldCleanup = context.AfterFunc(s.ctx, s.releaseAllHoldsOnSessionDone)
	return s, nil
}

// Catalog returns a defensive copy of the session's immutable catalog.
func (s *Session) Catalog() OperationCatalog {
	return cloneCatalog(s.catalog)
}

// Close prevents future actions, waits for an active mutation, and releases
// every session-owned pressed input before relinquishing the process-wide
// agent-session claim. A cleanup failure retains ownership so a later Close
// call can retry safely.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.stopHoldCleanup != nil {
			s.stopHoldCleanup()
		}
		s.cancel()
		s.readMu.Lock()
		s.readsClosed = true
		s.readMu.Unlock()
		s.readWG.Wait()
		<-s.actionGate
		s.closeViews()
		s.resetViewScratch()
		s.closeDamageRing()
		s.closeRecorder()
		s.closeCapabilityLeases()
		s.closeObservations()
		s.closeOCRAnalyzer()
		s.actionGate <- struct{}{}
	})

	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.cleanupComplete {
		return nil
	}
	s.dispatchMu.Lock()
	s.stopAllHoldTimersLocked(holdStateReleased)
	cleanupErr := s.releaseAllInputs()
	if cleanupErr == nil {
		s.clearHoldHistoryLocked()
	}
	s.dispatchMu.Unlock()
	if cleanupErr != nil {
		return cleanupErr
	}
	if !s.worker.isWedged() {
		if closer, ok := s.driver.(captureCloserDriver); ok {
			_ = s.doBackendCleanup(func() error {
				closer.CloseCapture()
				return nil
			})
		}
	}
	s.worker.close()
	s.cleanupComplete = true
	ownerMu.Lock()
	defer ownerMu.Unlock()
	if activeOwner == s {
		activeOwner = nil
	}
	return nil
}

// DryRun performs the same shape, policy, quota, capability, and cancellation
// preflight as Execute without injecting input or consuming action quota. A
// supplied observation precondition is recaptured and consumes observation
// quota because stale-target validation is a real sensitive read.
func (s *Session) DryRun(ctx context.Context, request ActionRequest) (ActionResult, error) {
	return s.run(ctx, request, true)
}

// Execute validates and serially performs one typed desktop mutation.
func (s *Session) Execute(ctx context.Context, request ActionRequest) (ActionResult, error) {
	return s.run(ctx, request, false)
}

func (s *Session) run(ctx context.Context, request ActionRequest, dryRun bool) (result ActionResult, returnErr error) {
	started := time.Now()
	id := fmt.Sprintf("action-%d", actionSerial.Add(1))
	resultOperation := request.Operation
	if !knownOperation(resultOperation) {
		resultOperation = ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-ctx.Done():
		result, returnErr = contextFailure(ctx, id, resultOperation, started)
		if !dryRun {
			s.recordNonSemanticAction(request, result, returnErr)
		}
		return result, returnErr
	case <-s.ctx.Done():
		result, returnErr = s.sessionFailure(id, resultOperation, started)
		if !dryRun {
			s.recordNonSemanticAction(request, result, returnErr)
		}
		return result, returnErr
	case <-s.actionGate:
	}
	defer func() {
		s.actionGate <- struct{}{}
	}()
	startGen, interruptCh := s.currentInterruptState()
	return s.runWithActionGateHeld(ctx, request, dryRun, id, started, startGen, interruptCh)
}

func (s *Session) runWithActionGateHeld(
	ctx context.Context,
	request ActionRequest,
	dryRun bool,
	id string,
	started time.Time,
	startGen uint64,
	interruptCh <-chan struct{},
) (result ActionResult, returnErr error) {
	resultOperation := request.Operation
	if !knownOperation(resultOperation) {
		resultOperation = ""
	}
	defer func() {
		if !dryRun {
			s.recordNonSemanticAction(request, result, returnErr)
		}
	}()
	if err := s.checkInterrupted(startGen); err != nil {
		return actionFailure(id, resultOperation, started, ErrorInterrupted, "agent operation interrupted", err)
	}
	if err := ctx.Err(); err != nil {
		return contextFailure(ctx, id, resultOperation, started)
	}
	select {
	case <-s.ctx.Done():
		return s.sessionFailure(id, resultOperation, started)
	default:
	}
	if s.isInputTainted() {
		return actionFailure(
			id, resultOperation, started, ErrorCleanupFailed,
			"pressed input cleanup failed; close the session before continuing",
			ErrInputCleanup,
		)
	}
	if s.worker.isWedged() {
		return actionFailure(
			id, resultOperation, started, ErrorTimedOut,
			"native backend worker timed out; close the session before continuing",
			ErrWorkerWedged,
		)
	}
	capability, ok := s.capability(request.Operation)
	if !ok {
		return invalidAction(id, resultOperation, started, "unknown operation")
	}
	if err := validateRequest(request); err != nil {
		return invalidAction(id, request.Operation, started, "%v", err)
	}
	if err := s.authorize(request); err != nil {
		return actionFailure(id, request.Operation, started, ErrorPolicyDenied, "agent policy denied the action", err)
	}
	if !capability.Available {
		code := capability.UnavailableCode
		if code == "" {
			code = ErrorUnavailable
		}
		return actionFailure(
			id, request.Operation, started, code,
			"operation is unavailable on the selected backend",
			capabilityUnavailableCause(code),
		)
	}
	if err := validateBackendRequest(request, capability); err != nil {
		code, message := classifyBackendError(err)
		return actionFailure(id, request.Operation, started, code, message, err)
	}
	if request.Operation != OperationHoldRelease {
		if s.used >= s.policy.MaxActions {
			return actionFailure(id, request.Operation, started, ErrorPolicyDenied, "agent policy action limit reached", ErrPolicyDenied)
		}
		if err := s.waitOrValidateActionRate(ctx, dryRun, startGen, interruptCh); err != nil {
			if errors.Is(err, ErrPolicyDenied) {
				return actionFailure(id, request.Operation, started, ErrorPolicyDenied, "agent policy action rate limit reached", err)
			}
			code, message := classifyBackendError(err)
			return actionFailure(id, request.Operation, started, code, message, err)
		}
	}
	if err := s.emitAudit(ctx, AuditEvent{
		Kind: AuditActionStarted, Operation: request.Operation, ActionID: id,
		PreconditionObservationID: preconditionID(request),
	}); err != nil {
		return actionFailure(id, request.Operation, started, ErrorAuditDelivery, "audit sink rejected action intent", err)
	}
	if err := ctx.Err(); err != nil {
		result, actionErr := contextFailure(ctx, id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	select {
	case <-s.ctx.Done():
		result, actionErr := s.sessionFailure(id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	default:
	}
	if err := s.validateActionTargets(ctx, request); err != nil {
		if errors.Is(err, ErrPolicyDenied) {
			result, actionErr := actionFailure(id, request.Operation, started, ErrorPolicyDenied, "agent policy denied the action", err)
			return s.finishFailedActionAudit(ctx, result, actionErr)
		}
		code, message := classifyBackendError(err)
		result, actionErr := actionFailure(id, request.Operation, started, code, message, err)
		result.Backend = capability.Backend
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	if err := ctx.Err(); err != nil {
		result, actionErr := contextFailure(ctx, id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	select {
	case <-s.ctx.Done():
		result, actionErr := s.sessionFailure(id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	default:
	}
	lineage, err := s.prepareActionLineage(ctx, request, dryRun)
	if err != nil {
		code, message := classifyLineageError(err)
		result, actionErr := actionFailure(id, request.Operation, started, code, message, err)
		result.Backend = capability.Backend
		result.PreconditionObservationID = preconditionID(request)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	if lineage != nil {
		defer lineage.release()
	}
	if err := ctx.Err(); err != nil {
		result, actionErr := contextFailure(ctx, id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	select {
	case <-s.ctx.Done():
		result, actionErr := s.sessionFailure(id, request.Operation, started)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	default:
	}
	if dryRun {
		lineage.release()
		result := ActionResult{
			ActionID: id, Operation: request.Operation, Status: ActionPlanned,
			Backend: capability.Backend, DurationMillis: time.Since(started).Milliseconds(),
			PreconditionObservationID: preconditionID(request),
		}
		return s.finishSuccessfulActionAudit(ctx, result)
	}
	holdLease, err := s.executeAuthorized(ctx, request, request.Precondition != nil, startGen, interruptCh)
	if err != nil {
		lineage.release()
		code, message := classifyBackendError(err)
		result, actionErr := actionFailure(id, request.Operation, started, code, message, err)
		if code == ErrorCleanupFailed || errors.Is(err, errPartialAction) || errors.Is(err, ErrWorkerWedged) {
			result.Status = ActionUnverified
		}
		result.Backend = capability.Backend
		result.PreconditionObservationID = preconditionID(request)
		return s.finishFailedActionAudit(ctx, result, actionErr)
	}
	s.lastActionCompleted = s.now()
	lineage.release()
	result = ActionResult{
		ActionID: id, Operation: request.Operation, Status: ActionSucceeded,
		Backend: capability.Backend, PreconditionObservationID: preconditionID(request),
		Hold: holdLease,
	}
	if request.Verification != nil {
		post, verification, verifyErr := s.verifyAction(ctx, id, request, lineage)
		result.Verification = &verification
		if post != nil {
			result.PostObservationID = post.ObservationID
		}
		if verifyErr != nil {
			code, message := classifyLineageError(verifyErr)
			actionErr := newActionError(code, request.Operation, message, verifyErr)
			if code == ErrorAuditDelivery && verification.Status == VerificationPassed {
				result.DurationMillis = time.Since(started).Milliseconds()
				finished, finishErr := s.finishSuccessfulActionAudit(ctx, result)
				if finishErr != nil {
					return finished, errors.Join(actionErr, finishErr)
				}
				return finished, actionErr
			}
			result.Status = ActionUnverified
			result.Error = actionErr
			result.DurationMillis = time.Since(started).Milliseconds()
			return s.finishFailedActionAudit(ctx, result, actionErr)
		}
	}
	result.DurationMillis = time.Since(started).Milliseconds()
	return s.finishSuccessfulActionAudit(ctx, result)
}

func capabilityUnavailableCause(code ErrorCode) error {
	switch code {
	case ErrorUnsupported:
		return robotgo.ErrNotSupported
	case ErrorPermissionDenied:
		return robotgo.ErrPermissionDenied
	default:
		return nil
	}
}

func (s *Session) sessionFailure(
	id string,
	operation Operation,
	started time.Time,
) (ActionResult, error) {
	if errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		return actionFailure(
			id, operation, started, ErrorTimedOut,
			"agent session lifetime expired", context.DeadlineExceeded,
		)
	}
	return actionFailure(
		id, operation, started, ErrorSessionClosed,
		"agent session is closed", ErrSessionClosed,
	)
}

func (s *Session) finishSuccessfulActionAudit(ctx context.Context, result ActionResult) (ActionResult, error) {
	if err := s.emitAudit(ctx, actionFinishedEvent(result)); err != nil {
		return result, newActionError(ErrorAuditDelivery, result.Operation, "action completed but audit delivery failed", err)
	}
	return result, nil
}

func (s *Session) finishFailedActionAudit(ctx context.Context, result ActionResult, actionErr error) (ActionResult, error) {
	if err := s.emitAudit(ctx, actionFinishedEvent(result)); err != nil {
		return result, errors.Join(actionErr,
			newActionError(ErrorAuditDelivery, result.Operation, "action completed but audit delivery failed", err))
	}
	return result, actionErr
}

func actionFinishedEvent(result ActionResult) AuditEvent {
	event := AuditEvent{
		Kind: AuditActionFinished, Operation: result.Operation, ActionID: result.ActionID,
		PreconditionObservationID: result.PreconditionObservationID,
		PostObservationID:         result.PostObservationID, ActionStatus: result.Status,
	}
	if result.Error != nil {
		event.ErrorCode = result.Error.Code
	}
	if result.Verification != nil {
		event.VerificationStatus = result.Verification.Status
		event.VerificationAttempts = result.Verification.Attempts
	}
	return event
}

func preconditionID(request ActionRequest) string {
	if request.Precondition == nil {
		return ""
	}
	return request.Precondition.ObservationID
}

type displayBounds struct {
	x      int
	y      int
	width  int
	height int
}

func (b displayBounds) contains(x, y int) bool {
	return containsAxis(x, b.x, b.width) && containsAxis(y, b.y, b.height)
}

func containsAxis(value, minimum, size int) bool {
	return size > 0 && value >= minimum && uint(value)-uint(minimum) < uint(size)
}

func (s *Session) driverDisplayBounds(ctx context.Context, displayID int) (displayBounds, error) {
	return doBackendReadValue(s, ctx, func() (displayBounds, error) {
		return s.driver.DisplayBounds(displayID)
	})
}

func (s *Session) validateMoveTarget(ctx context.Context, move MoveAction) error {
	bounds, err := s.driverDisplayBounds(ctx, move.DisplayID)
	if err != nil {
		return err
	}
	if !bounds.contains(move.X, move.Y) {
		return ErrPolicyDenied
	}
	return nil
}

func (s *Session) validateActionTargets(ctx context.Context, request ActionRequest) error {
	switch request.Operation {
	case OperationMove:
		if err := s.validateRequiredHold(request.Move.RequireHoldID); err != nil {
			return err
		}
		return s.validateMoveTarget(ctx, *request.Move)
	case OperationMoveRelative:
		if err := s.validateRequiredHold(request.MoveRelative.RequireHoldID); err != nil {
			return err
		}
		return s.verifyActiveFocusGate(ctx, request.MoveRelative.TargetAppID)
	case OperationHoldAcquire:
		return s.validateHoldAcquireTargets(ctx, *request.HoldAcquire)
	case OperationHoldRelease:
		return s.validateRequiredHold(request.HoldRelease.HoldID)
	case OperationClick:
		if err := s.checkActiveHoldConflict(request); err != nil {
			return err
		}
		if clickCompletePoint(*request.Click) {
			return s.validateMoveTarget(ctx, MoveAction{
				X: *request.Click.X, Y: *request.Click.Y, DisplayID: *request.Click.DisplayID,
			})
		}
		return nil
	case OperationScroll:
		return s.validateMoveTarget(ctx, MoveAction{
			X: request.Scroll.TargetX, Y: request.Scroll.TargetY,
			DisplayID: request.Scroll.DisplayID,
		})
	case OperationDrag:
		if err := s.checkActiveHoldConflict(request); err != nil {
			return err
		}
		bounds, err := s.driverDisplayBounds(ctx, request.Drag.DisplayID)
		if err != nil {
			return err
		}
		if !bounds.contains(request.Drag.StartX, request.Drag.StartY) ||
			!bounds.contains(request.Drag.EndX, request.Drag.EndY) {
			return ErrPolicyDenied
		}
		return nil
	case OperationKeyChord:
		if err := s.checkActiveHoldConflict(request); err != nil {
			return err
		}
		return s.validateActiveWindow(ctx, *request.KeyChord)
	case OperationActivate:
		return s.validateWindowIdentity(ctx, *request.Activate)
	default:
		return nil
	}
}

func (s *Session) capability(operation Operation) (OperationCapability, bool) {
	for _, capability := range s.catalog.Operations {
		if capability.Operation == operation {
			return capability, true
		}
	}
	return OperationCapability{}, false
}

func validateBackendRequest(request ActionRequest, capability OperationCapability) error {
	switch request.Operation {
	case OperationScroll:
		if request.Scroll == nil || request.Scroll.DeltaX == 0 {
			return nil
		}
		for _, axis := range capability.ScrollAxes {
			if axis == ScrollAxisHorizontal {
				return nil
			}
		}
		return fmt.Errorf(
			"%w: backend %q does not support horizontal scrolling",
			robotgo.ErrNotSupported,
			capability.Backend,
		)
	case OperationMoveRelative:
		if request.MoveRelative == nil {
			return nil
		}
		if request.MoveRelative.TargetAppID != "" {
			if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeAppID) {
				return fmt.Errorf(
					"%w: backend %q does not support active-window app-identity relative pointer movement",
					robotgo.ErrNotSupported,
					capability.Backend,
				)
			}
			return nil
		}
		if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeAppID) &&
			!hasFocusScopeMode(capability.FocusScopeModes, FocusScopeUnscoped) {
			return fmt.Errorf(
				"%w: backend %q does not support active-window app-identity or unscoped relative pointer movement",
				robotgo.ErrNotSupported,
				capability.Backend,
			)
		}
		return nil
	case OperationHoldAcquire:
		if request.HoldAcquire == nil {
			return nil
		}
		kindSupported := false
		for _, kind := range capability.HoldTargetKinds {
			if kind == request.HoldAcquire.Kind {
				kindSupported = true
				break
			}
		}
		if !kindSupported {
			return fmt.Errorf(
				"%w: backend %q does not support %s holds",
				robotgo.ErrNotSupported,
				capability.Backend,
				request.HoldAcquire.Kind,
			)
		}
		if request.HoldAcquire.TargetAppID != "" {
			if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeAppID) {
				return fmt.Errorf(
					"%w: backend %q does not support active-window app-identity holds",
					robotgo.ErrNotSupported,
					capability.Backend,
				)
			}
			return nil
		}
		if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeAppID) &&
			!hasFocusScopeMode(capability.FocusScopeModes, FocusScopeUnscoped) {
			return fmt.Errorf(
				"%w: backend %q does not support active-window app-identity or unscoped holds",
				robotgo.ErrNotSupported,
				capability.Backend,
			)
		}
		return nil
	case OperationKeyChord:
		if request.KeyChord == nil {
			return nil
		}
		if request.KeyChord.TargetPID > 0 {
			if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeProcess) {
				return fmt.Errorf(
					"%w: backend %q does not support process-targeted keyboard chords",
					robotgo.ErrNotSupported,
					capability.Backend,
				)
			}
			return nil
		}
		if !hasFocusScopeMode(capability.FocusScopeModes, FocusScopeAppID) &&
			!hasFocusScopeMode(capability.FocusScopeModes, FocusScopeUnscoped) {
			return fmt.Errorf(
				"%w: backend %q does not support active-window app-identity or unscoped keyboard chords",
				robotgo.ErrNotSupported,
				capability.Backend,
			)
		}
		return nil
	default:
		return nil
	}
}

func (s *Session) authorize(request ActionRequest) error {
	if _, allowed := s.policy.allowOperation[request.Operation]; !allowed {
		return ErrPolicyDenied
	}
	_, policyConfirmation := s.policy.requireConfirmation[request.Operation]
	if (policyConfirmation || mandatoryConfirmation(request.Operation)) && !request.Confirmed {
		return ErrPolicyDenied
	}
	if request.Move != nil {
		if _, allowed := s.policy.allowDisplay[request.Move.DisplayID]; !allowed {
			return ErrPolicyDenied
		}
	}
	if request.MoveRelative != nil {
		if relativeMoveDistance(*request.MoveRelative) > s.policy.MaxRelativeDistance ||
			request.MoveRelative.Steps > s.policy.MaxRelativeSteps ||
			request.MoveRelative.DurationMillis > s.policy.MaxRelativeDurationMillis {
			return ErrPolicyDenied
		}
		if err := s.authorizeActiveFocusTarget(request.MoveRelative.TargetAppID); err != nil {
			return err
		}
	}
	if request.Click != nil && request.Click.Double && !s.policy.AllowDoubleClick {
		return ErrPolicyDenied
	}
	if request.Click != nil {
		if _, allowed := s.policy.allowButton[request.Click.Button]; !allowed {
			return ErrPolicyDenied
		}
		if request.Click.DisplayID != nil {
			if _, allowed := s.policy.allowDisplay[*request.Click.DisplayID]; !allowed {
				return ErrPolicyDenied
			}
		}
	}
	if request.TypeText != nil && utf8.RuneCountInString(request.TypeText.Text) > s.policy.MaxTextRunes {
		return ErrPolicyDenied
	}
	if request.Scroll != nil {
		if _, allowed := s.policy.allowDisplay[request.Scroll.DisplayID]; !allowed ||
			request.Scroll.Events > s.policy.MaxScrollEvents ||
			scrollDistance(*request.Scroll) > s.policy.MaxScrollDistance {
			return ErrPolicyDenied
		}
	}
	if request.Drag != nil {
		if _, allowed := s.policy.allowDisplay[request.Drag.DisplayID]; !allowed {
			return ErrPolicyDenied
		}
		if _, allowed := s.policy.allowButton[request.Drag.Button]; !allowed ||
			dragDistance(*request.Drag) > s.policy.MaxDragDistance ||
			request.Drag.DurationMillis > s.policy.MaxDragDurationMillis {
			return ErrPolicyDenied
		}
	}
	if request.KeyChord != nil {
		if _, allowed := s.policy.allowKey[request.KeyChord.Key]; !allowed ||
			uint32(len(request.KeyChord.Modifiers)+1) > s.policy.MaxChordKeys {
			return ErrPolicyDenied
		}
		for _, modifier := range request.KeyChord.Modifiers {
			if _, allowed := s.policy.allowModifier[modifier]; !allowed {
				return ErrPolicyDenied
			}
		}
		if err := s.authorizeFocusTarget(request.KeyChord.TargetPID); err != nil {
			return err
		}
	}
	if request.HoldAcquire != nil {
		if err := s.authorizeHoldAcquire(*request.HoldAcquire); err != nil {
			return err
		}
	}
	if request.Activate != nil {
		identity := windowTargetIdentity{target: request.Activate.Target, kind: request.Activate.Kind}
		if _, allowed := s.policy.allowWindow[identity]; !allowed {
			return ErrPolicyDenied
		}
	}
	return nil
}

func validateRequest(request ActionRequest) error {
	switch request.Operation {
	case OperationObserve:
		return errors.New("desktop.observe must use Session.Observe")
	case OperationFindColor:
		return errors.New("desktop.find-color must use Session.FindColor")
	case OperationWaitColor:
		return errors.New("desktop.wait-color must use Session.WaitColor")
	case OperationWaitChange:
		return errors.New("desktop.wait-change must use Session.WaitChange")
	case OperationWaitStable:
		return errors.New("desktop.wait-stable must use Session.WaitStable")
	case OperationJudgeVisual:
		return errors.New("desktop.judge-visual must use Session.JudgeVisual")
	}
	if request.Precondition != nil {
		if !validObservationID(request.Precondition.ObservationID) {
			return errors.New("precondition requires a valid RobotGo observation ID")
		}
		if math.IsNaN(request.Precondition.MaxDiff) || math.IsInf(request.Precondition.MaxDiff, 0) ||
			request.Precondition.MaxDiff < 0 || request.Precondition.MaxDiff > 1 {
			return errors.New("precondition max_diff must be between 0 and 1")
		}
	}
	if request.Verification != nil {
		if request.Precondition == nil {
			return errors.New("verification requires an observation precondition")
		}
		switch request.Verification.Condition {
		case VerificationCaptureChanged, VerificationCaptureUnchanged:
		default:
			return errors.New("unsupported verification condition")
		}
	}
	payloads := 0
	if request.Move != nil {
		payloads++
	}
	if request.MoveRelative != nil {
		payloads++
	}
	if request.Click != nil {
		payloads++
	}
	if request.Scroll != nil {
		payloads++
	}
	if request.Drag != nil {
		payloads++
	}
	if request.TypeText != nil {
		payloads++
	}
	if request.KeyChord != nil {
		payloads++
	}
	if request.HoldAcquire != nil {
		payloads++
	}
	if request.HoldRelease != nil {
		payloads++
	}
	if request.Activate != nil {
		payloads++
	}
	if payloads != 1 {
		return errors.New("exactly one action payload is required")
	}
	switch request.Operation {
	case OperationMove:
		if request.Move == nil || request.Move.DisplayID < 0 {
			return errors.New("move requires a non-negative display ID")
		}
		if request.Move.RequireHoldID != "" && !validHoldID(request.Move.RequireHoldID) {
			return errors.New("move require_hold_id must be a valid hold lease ID")
		}
	case OperationMoveRelative:
		if request.MoveRelative == nil ||
			(request.MoveRelative.DX == 0 && request.MoveRelative.DY == 0) ||
			request.MoveRelative.DurationMillis < 0 {
			return errors.New("relative move requires a non-zero delta and non-negative duration")
		}
		if request.MoveRelative.Steps == 1 && request.MoveRelative.DurationMillis > 0 {
			return errors.New("single-step relative move cannot combine steps=1 with positive duration_ms")
		}
		if request.MoveRelative.TargetAppID != "" && !validWindowAppID(request.MoveRelative.TargetAppID) {
			return errors.New("relative move target_app_id must be a bounded valid UTF-8 identifier without control characters or surrounding whitespace")
		}
		if request.MoveRelative.RequireHoldID != "" && !validHoldID(request.MoveRelative.RequireHoldID) {
			return errors.New("relative move require_hold_id must be a valid hold lease ID")
		}
	case OperationClick:
		if request.Click == nil {
			return errors.New("click payload does not match operation")
		}
		if !validMouseButton(request.Click.Button) {
			return errors.New("unsupported mouse button")
		}
		if clickHasPoint(*request.Click) {
			if !clickCompletePoint(*request.Click) || *request.Click.DisplayID < 0 {
				return errors.New("click target coordinates require x, y, and a non-negative display_id")
			}
		}
		if request.Click.DwellMillis < 0 || request.Click.DwellMillis > maxAgentClickDwellMS {
			return fmt.Errorf("click dwell_ms must be between 0 and %d", maxAgentClickDwellMS)
		}
	case OperationScroll:
		if request.Scroll == nil || request.Scroll.DisplayID < 0 ||
			request.Scroll.Events == 0 ||
			request.Scroll.DeltaX == 0 && request.Scroll.DeltaY == 0 {
			return errors.New("scroll requires a display, non-zero delta, and positive event count")
		}
	case OperationDrag:
		if request.Drag == nil || request.Drag.DisplayID < 0 ||
			!validMouseButton(request.Drag.Button) ||
			request.Drag.DurationMillis <= 0 ||
			request.Drag.StartX == request.Drag.EndX && request.Drag.StartY == request.Drag.EndY {
			return errors.New("drag requires a display, button, distinct coordinates, and positive duration")
		}
	case OperationTypeText:
		if request.TypeText == nil || request.TypeText.Text == "" || !utf8.ValidString(request.TypeText.Text) {
			return errors.New("type-text requires non-empty valid UTF-8")
		}
	case OperationKeyChord:
		if request.KeyChord == nil || !validChordKey(request.KeyChord.Key) ||
			request.KeyChord.TargetPID < 0 {
			return errors.New("keyboard chord requires one canonical supported key and non-negative target PID")
		}
		if request.KeyChord.DwellMillis < 0 || request.KeyChord.DwellMillis > maxAgentChordDwellMS {
			return fmt.Errorf("keyboard chord dwell_ms must be between 0 and %d", maxAgentChordDwellMS)
		}
		if request.KeyChord.Repeat > maxAgentChordRepeat {
			return fmt.Errorf("keyboard chord repeat must be at most %d", maxAgentChordRepeat)
		}
		if request.KeyChord.RepeatIntervalMillis < 0 || request.KeyChord.RepeatIntervalMillis > maxAgentChordRepeatIntervalMS {
			return fmt.Errorf("keyboard chord repeat_interval_ms must be between 0 and %d", maxAgentChordRepeatIntervalMS)
		}
		if request.KeyChord.Repeat <= 1 && request.KeyChord.RepeatIntervalMillis > 0 {
			return errors.New("keyboard chord repeat_interval_ms requires repeat > 1")
		}
		seen := make(map[KeyModifier]struct{}, len(request.KeyChord.Modifiers))
		for _, modifier := range request.KeyChord.Modifiers {
			if !validKeyModifier(modifier) {
				return errors.New("keyboard chord contains an unsupported modifier")
			}
			if _, duplicate := seen[modifier]; duplicate {
				return errors.New("keyboard chord contains a duplicate modifier")
			}
			seen[modifier] = struct{}{}
		}
	case OperationHoldAcquire:
		if err := validateHoldAcquireAction(request.HoldAcquire); err != nil {
			return err
		}
	case OperationHoldRelease:
		if request.HoldRelease == nil || !validHoldID(request.HoldRelease.HoldID) {
			return errors.New("hold.release requires a valid hold_id")
		}
	case OperationActivate:
		if request.Activate == nil || request.Activate.Target <= 0 ||
			!validWindowTargetKind(request.Activate.Kind) {
			return errors.New("window activation requires a positive target and valid kind")
		}
	default:
		return errors.New("unknown operation")
	}
	return nil
}

func (s *Session) execute(ctx context.Context, request ActionRequest, recheckFocus bool, startGen uint64, interruptCh <-chan struct{}) (*HoldLease, error) {
	switch request.Operation {
	case OperationMove:
		if err := s.validateRequiredHoldLocked(request.Move.RequireHoldID); err != nil {
			return nil, err
		}
		return nil, ambiguousMutationError(
			s.doBackendMutation(ctx, func() error {
				return s.driver.MoveImmediate(request.Move.X, request.Move.Y, request.Move.DisplayID)
			}),
		)
	case OperationMoveRelative:
		if err := s.validateRequiredHoldLocked(request.MoveRelative.RequireHoldID); err != nil {
			return nil, err
		}
		return nil, s.executeMoveRelative(ctx, *request.MoveRelative, recheckFocus, startGen, interruptCh)
	case OperationClick:
		if err := s.checkActiveHoldConflictLocked(request); err != nil {
			return nil, err
		}
		return nil, s.executeClick(ctx, *request.Click, startGen, interruptCh)
	case OperationScroll:
		return nil, s.executeScroll(ctx, *request.Scroll)
	case OperationDrag:
		if err := s.checkActiveHoldConflictLocked(request); err != nil {
			return nil, err
		}
		return nil, s.executeDrag(ctx, *request.Drag, startGen, interruptCh)
	case OperationTypeText:
		return nil, ambiguousMutationError(
			s.doBackendMutation(ctx, func() error {
				return s.driver.TypeTextImmediate(request.TypeText.Text)
			}),
		)
	case OperationKeyChord:
		if err := s.checkActiveHoldConflictLocked(request); err != nil {
			return nil, err
		}
		return nil, s.executeKeyChord(ctx, *request.KeyChord, recheckFocus, startGen, interruptCh)
	case OperationHoldAcquire:
		return s.executeHoldAcquire(ctx, *request.HoldAcquire, recheckFocus)
	case OperationHoldRelease:
		return nil, s.executeHoldRelease(ctx, *request.HoldRelease)
	case OperationActivate:
		return nil, s.executeActivate(ctx, *request.Activate)
	default:
		return nil, fmt.Errorf("%w: unknown operation", robotgo.ErrNotSupported)
	}
}

func (s *Session) executeAuthorized(ctx context.Context, request ActionRequest, recheckFocus bool, startGen uint64, interruptCh <-chan struct{}) (*HoldLease, error) {
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()
	if s.expireDueHoldsLocked(s.now()) {
		recheckFocus = true
	}
	if s.inputTainted {
		return nil, ErrInputCleanup
	}
	if err := s.checkInterrupted(startGen); err != nil {
		return nil, err
	}
	if err := s.executionError(ctx); err != nil {
		return nil, err
	}
	if request.Operation != OperationHoldRelease {
		if !s.policy.PaceActionInterval {
			if err := s.validateActionRate(); err != nil {
				return nil, err
			}
		}
		s.used++
		s.lastAction = s.now()
	}
	return s.execute(ctx, request, recheckFocus, startGen, interruptCh)
}

func classifyBackendError(err error) (ErrorCode, string) {
	switch {
	case errors.Is(err, ErrSessionClosed):
		return ErrorSessionClosed, "agent session is closed"
	case errors.Is(err, ErrPolicyDenied):
		return ErrorPolicyDenied, "agent policy denied the action"
	case errors.Is(err, ErrStaleTarget):
		return ErrorStaleTarget, "agent observation target is stale"
	case errors.Is(err, ErrLeaseRequired):
		return ErrorLeaseRequired, "semantic capability lease is required"
	case errors.Is(err, ErrLeaseInvalid):
		return ErrorLeaseInvalid, "semantic capability lease is invalid"
	case errors.Is(err, ErrLeaseExpired):
		return ErrorLeaseExpired, "semantic capability lease is expired"
	case errors.Is(err, ErrLeaseConsumed):
		return ErrorLeaseConsumed, "semantic capability lease is consumed"
	case errors.Is(err, ErrLeaseMismatch):
		return ErrorLeaseMismatch, "semantic capability lease binding does not match"
	case errors.Is(err, ErrHoldInvalid):
		return ErrorHoldInvalid, "input hold lease is invalid"
	case errors.Is(err, ErrHoldExpired):
		return ErrorHoldExpired, "input hold lease is expired"
	case errors.Is(err, ErrHoldReleased):
		return ErrorHoldReleased, "input hold lease is already released"
	case errors.Is(err, ErrInputCleanup):
		return ErrorCleanupFailed, "pressed input cleanup failed; do not retry the action"
	case errors.Is(err, ErrInterrupted):
		return ErrorInterrupted, "agent operation interrupted"
	case errors.Is(err, ErrWorkerWedged):
		return ErrorTimedOut, "native backend worker timed out; close the session before continuing"
	case errors.Is(err, context.DeadlineExceeded):
		return ErrorTimedOut, "backend action deadline exceeded"
	case errors.Is(err, context.Canceled):
		return ErrorCanceled, "backend action canceled"
	case isBackendTimeout(err):
		return ErrorTimedOut, "desktop backend operation timed out"
	case errors.Is(err, robotgo.ErrNotSupported):
		return ErrorUnsupported, "operation is unsupported by the selected backend"
	case errors.Is(err, robotgo.ErrPermissionDenied):
		return ErrorPermissionDenied, "desktop permission denied"
	default:
		return ErrorBackendFailure, "desktop backend operation failed"
	}
}

func isBackendTimeout(err error) bool {
	var timeout interface {
		Timeout() bool
	}
	return errors.As(err, &timeout) && timeout.Timeout()
}
