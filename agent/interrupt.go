package agent

import (
	"context"
	"errors"
	"time"
)

func (s *Session) interruptSessionStateError() error {
	if err := s.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return &ActionError{
				Code:    ErrorTimedOut,
				Message: "agent session lifetime expired",
				cause:   context.DeadlineExceeded,
			}
		}
		return &ActionError{
			Code:    ErrorSessionClosed,
			Message: "agent session is closed",
			cause:   ErrSessionClosed,
		}
	}
	return nil
}

// InterruptResult reports the outcome of an out-of-band Session.Interrupt call.
type InterruptResult struct {
	Interrupted    bool  `json:"interrupted"`
	ReleasedHolds  int   `json:"released_holds"`
	DurationMillis int64 `json:"duration_ms"`
}

func (s *Session) currentInterruptState() (uint64, <-chan struct{}) {
	s.interruptMu.Lock()
	defer s.interruptMu.Unlock()
	return s.interruptGen, s.interruptCh
}

func (s *Session) checkInterrupted(startGen uint64) error {
	s.interruptMu.Lock()
	current := s.interruptGen
	s.interruptMu.Unlock()
	if current != startGen {
		return ErrInterrupted
	}
	return nil
}

func (s *Session) triggerInterrupt() {
	s.interruptMu.Lock()
	s.interruptGen++
	close(s.interruptCh)
	s.interruptCh = make(chan struct{})
	s.interruptMu.Unlock()
}

// Interrupt immediately preempts any in-flight cooperative wait, stepped move,
// drag, dwell action, visual wait, or compound batch and deterministically
// releases all active session-owned holds and pressed inputs without blocking
// behind Session.actionGate.
func (s *Session) Interrupt() (InterruptResult, error) {
	started := time.Now()
	if s == nil {
		return InterruptResult{}, ErrSessionClosed
	}
	if err := s.interruptSessionStateError(); err != nil {
		return InterruptResult{}, err
	}

	// Step 1: Wake all in-flight cooperative waits immediately without waiting
	// for actionGate or dispatchMu.
	s.triggerInterrupt()

	// Step 2: Acquire dispatchMu (which any woken wait releases immediately)
	// and release all active hold leases and pressed inputs.
	s.dispatchMu.Lock()
	if err := s.interruptSessionStateError(); err != nil {
		s.dispatchMu.Unlock()
		return InterruptResult{}, err
	}
	releasedHolds := len(s.activeHolds)
	s.stopAllHoldTimersLocked(holdStateReleased)
	cleanupErr := s.releaseAllInputs()
	s.dispatchMu.Unlock()

	result := InterruptResult{
		Interrupted:    true,
		ReleasedHolds:  releasedHolds,
		DurationMillis: time.Since(started).Milliseconds(),
	}
	if cleanupErr != nil {
		return result, &ActionError{
			Code:    ErrorCleanupFailed,
			Message: "pressed input cleanup failed during interrupt",
			cause:   cleanupErr,
		}
	}
	return result, nil
}
