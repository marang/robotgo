package agent

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"
)

// ErrWorkerWedged reports that the session's OS-thread-pinned native backend
// worker is blocked or tainted by a previously timed-out native call.
var ErrWorkerWedged = errors.New("agent native backend worker is blocked or tainted")

// errWorkerNotDispatched marks an error returned before a job was handed to
// the worker loop, proving the native backend function never started.
var errWorkerNotDispatched = errors.New("agent native backend job was not dispatched")

type workerJob struct {
	run  func() error
	done chan error
}

// osThreadWorker executes all stateful native backend operations on one
// dedicated goroutine pinned via runtime.LockOSThread. It fails closed without
// spawning concurrent OS threads if a native call exceeds its deadline.
type osThreadWorker struct {
	jobs   chan workerJob
	stop   chan struct{}
	exited chan struct{}

	stopOnce sync.Once
	mu       sync.Mutex
	inFlight bool // owned solely by loop()
	wedged   bool
	closed   bool
}

func newOSThreadWorker() *osThreadWorker {
	w := &osThreadWorker{
		jobs:   make(chan workerJob),
		stop:   make(chan struct{}),
		exited: make(chan struct{}),
	}
	go w.loop()
	return w
}

func (w *osThreadWorker) loop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(w.exited)

	for {
		select {
		case <-w.stop:
			return
		case job := <-w.jobs:
			w.mu.Lock()
			w.inFlight = true
			w.mu.Unlock()
			err := job.run()
			w.mu.Lock()
			w.inFlight = false
			w.mu.Unlock()
			job.done <- err
		}
	}
}

func (w *osThreadWorker) do(
	ctx context.Context,
	sessionCtx context.Context,
	mutation bool,
	actionTimeout time.Duration,
	fn func() error,
) error {
	if w == nil {
		return fn()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(errWorkerNotDispatched, err)
	}
	if sessionCtx != nil {
		if err := sessionCtx.Err(); err != nil {
			return errors.Join(errWorkerNotDispatched, workerSessionErr(sessionCtx))
		}
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return errors.Join(errWorkerNotDispatched, ErrSessionClosed)
	}
	if w.wedged {
		w.mu.Unlock()
		return errors.Join(errWorkerNotDispatched, ErrWorkerWedged)
	}
	w.mu.Unlock()

	job := workerJob{
		run:  fn,
		done: make(chan error, 1),
	}
	var sessionDone <-chan struct{}
	if sessionCtx != nil {
		sessionDone = sessionCtx.Done()
	}

	// Wait for the pinned OS thread to accept the job. If a healthy background
	// doCleanup (e.g. hold-lease timer) is finishing, this waits briefly instead
	// of spuriously reporting ErrWorkerWedged. If actionTimeout expires before
	// dispatch, the worker thread is stuck and fails closed as ErrWorkerWedged.
	var dispatchTimer *time.Timer
	var dispatchTimeoutCh <-chan time.Time
	if actionTimeout > 0 {
		dispatchTimer = time.NewTimer(actionTimeout)
		dispatchTimeoutCh = dispatchTimer.C
	}
	select {
	case w.jobs <- job:
		if dispatchTimer != nil {
			dispatchTimer.Stop()
		}
	case <-ctx.Done():
		if dispatchTimer != nil {
			dispatchTimer.Stop()
		}
		return errors.Join(errWorkerNotDispatched, ctx.Err())
	case <-sessionDone:
		if dispatchTimer != nil {
			dispatchTimer.Stop()
		}
		return errors.Join(errWorkerNotDispatched, workerSessionErr(sessionCtx))
	case <-w.stop:
		if dispatchTimer != nil {
			dispatchTimer.Stop()
		}
		return errors.Join(errWorkerNotDispatched, ErrSessionClosed)
	case <-dispatchTimeoutCh:
		w.mu.Lock()
		w.wedged = true
		w.mu.Unlock()
		return errors.Join(errWorkerNotDispatched, ErrWorkerWedged)
	}

	if mutation {
		if actionTimeout <= 0 {
			return <-job.done
		}
		timer := time.NewTimer(actionTimeout)
		defer timer.Stop()
		select {
		case err := <-job.done:
			return err
		case <-timer.C:
			select {
			case err := <-job.done:
				return err
			default:
			}
			w.mu.Lock()
			w.wedged = true
			w.mu.Unlock()
			return context.DeadlineExceeded
		}
	}

	// Read-only native calls (e.g. DisplayBounds, ActiveWindowIdentity) honor
	// caller context deadlines/cancellation as well as actionTimeout.
	readCtx := ctx
	cancelRead := func() {}
	if actionTimeout > 0 {
		readCtx, cancelRead = context.WithTimeout(ctx, actionTimeout)
	}
	defer cancelRead()
	select {
	case err := <-job.done:
		return err
	case <-readCtx.Done():
		select {
		case err := <-job.done:
			return err
		default:
		}
		return readCtx.Err()
	}
}

// doCleanup runs release/cleanup calls during cancellation or Session.Close on
// the same pinned OS thread. Unlike new user actions, cleanup still executes if
// a prior canceled mutation already unwound and freed the worker thread, while
// failing closed within timeout if the OS thread remains genuinely stuck in C.
func (w *osThreadWorker) doCleanup(timeout time.Duration, fn func() error) error {
	if w == nil {
		return fn()
	}
	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrSessionClosed
	}
	w.mu.Unlock()

	job := workerJob{
		run:  fn,
		done: make(chan error, 1),
	}
	select {
	case w.jobs <- job:
	case <-ctx.Done():
		return ErrWorkerWedged
	case <-w.stop:
		return ErrSessionClosed
	}
	select {
	case err := <-job.done:
		return err
	case <-ctx.Done():
		w.mu.Lock()
		w.wedged = true
		w.mu.Unlock()
		return ErrWorkerWedged
	}
}

func (w *osThreadWorker) isWedged() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wedged
}

func (w *osThreadWorker) close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.closed = true
	stuck := w.inFlight || w.wedged
	w.mu.Unlock()

	w.stopOnce.Do(func() {
		close(w.stop)
	})
	if !stuck {
		<-w.exited
	}
}

func workerSessionErr(sessionCtx context.Context) error {
	if errors.Is(sessionCtx.Err(), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrSessionClosed
}

func (s *Session) actionTimeout() time.Duration {
	return time.Duration(s.policy.ActionTimeoutMillis) * time.Millisecond
}

func (s *Session) doBackendRead(ctx context.Context, fn func() error) error {
	return s.worker.do(ctx, s.ctx, false, s.actionTimeout(), fn)
}

func doBackendReadValue[T any](s *Session, ctx context.Context, fn func() (T, error)) (T, error) {
	ch := make(chan T, 1)
	err := s.doBackendRead(ctx, func() error {
		val, lookupErr := fn()
		if lookupErr != nil {
			return lookupErr
		}
		ch <- val
		return nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return <-ch, nil
}

func (s *Session) doBackendMutation(ctx context.Context, fn func() error) error {
	err := s.worker.do(ctx, s.ctx, true, s.actionTimeout(), fn)
	if err != nil && s.worker.isWedged() && len(s.pressedInputs) > 0 {
		s.inputTainted = true
	}
	return err
}

func (s *Session) doBackendCleanup(fn func() error) error {
	return s.worker.doCleanup(s.actionTimeout(), fn)
}
