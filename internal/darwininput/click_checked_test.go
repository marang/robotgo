package darwininput

import (
	"errors"
	"slices"
	"testing"
	"time"

	"go.izoone.com/robotgo/internal/pointerclick"
)

func (*fakeInputSystem) CheckPointerTarget(point) error { return nil }

type staleQuartzObservation struct {
	*fakeInputSystem
	stale bool
}

func (s *staleQuartzObservation) CursorPosition() (point, error) {
	// The first read after a move can still return the old cursor.
	if s.stale && s.location == (point{4, 6}) {
		s.stale = false
		return point{3, 6}, nil
	}
	return s.fakeInputSystem.CursorPosition()
}

func TestCheckedQuartzWaitsForObservationWithoutReposting(t *testing.T) {
	for _, name := range []string{"smooth", "move and click"} {
		t.Run(name, func(t *testing.T) {
			s := &staleQuartzObservation{&fakeInputSystem{location: point{3, 6}, buttons: make(map[uint32]bool)}, true}
			var waits int
			b := newBackend(func() (inputSystem, error) { return s, nil }, func(delay time.Duration) {
				if delay == 10*time.Millisecond {
					waits++
				}
			})
			run := func() error { return b.MoveSmoothChecked(4, 6, false, 0, 0) }
			wantPosts := 1
			if name == "move and click" {
				run = func() error { return b.MoveClickChecked(pointerclick.Plan{X: 4, Y: 6, Button: "left"}) }
				wantPosts = 3
			}
			if err := run(); err != nil {
				t.Fatal(err)
			}
			if waits != 1 || s.postMouseCalls != wantPosts {
				t.Fatalf("posts=%d waits=%d; want %d posts and one wait", s.postMouseCalls, waits, wantPosts)
			}
		})
	}
}

func TestCheckedQuartzClickPreservesTimingAndNativeClickCounts(t *testing.T) {
	s := &fakeInputSystem{buttons: make(map[uint32]bool)}
	var delays []time.Duration
	b := newBackend(func() (inputSystem, error) { return s, nil }, func(delay time.Duration) { delays = append(delays, delay) })
	p := pointerclick.Plan{X: -4, Y: 22, Button: "left", Double: true, BeforeClick: 17 * time.Millisecond}
	if err := b.MoveClickChecked(p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(delays, []time.Duration{p.BeforeClick, doubleClickGap}) {
		t.Fatal(delays)
	}
	target := point{-4, 22}
	want := []recordedMouseEvent{
		{eventMouseMoved, target, buttonLeft, 0},
		{eventLeftMouseDown, target, buttonLeft, 1}, {eventLeftMouseUp, target, buttonLeft, 1},
		{eventLeftMouseDown, target, buttonLeft, 2}, {eventLeftMouseUp, target, buttonLeft, 2},
	}
	if !slices.Equal(s.mouseEvents, want) {
		t.Fatal(s.mouseEvents)
	}
}

func TestCheckedClickDoesNotPulseAfterCursorDisplacement(t *testing.T) {
	s := &fakeInputSystem{buttons: make(map[uint32]bool)}
	p := pointerclick.Plan{X: 44, Y: 52, Button: "right", Double: true}
	b := newBackend(func() (inputSystem, error) { return s, nil }, func(delay time.Duration) {
		if delay == doubleClickGap {
			s.location = point{X: 45, Y: 52}
		}
	})
	if err := b.MoveClickChecked(p); err == nil {
		t.Fatal("reported double click despite cursor displacement")
	}
	if len(s.mouseEvents) != 3 {
		t.Fatalf("expected move and one pulse only, got %v", s.mouseEvents)
	}
	for _, e := range s.mouseEvents[1:] {
		if e.location != (point{44, 52}) || e.clickState != 1 || e.button != buttonRight {
			t.Fatal(e)
		}
	}
}

func TestCheckedQuartzClickPreservesForeignHoldAndRetryableRelease(t *testing.T) {
	s := &fakeInputSystem{buttons: map[uint32]bool{buttonLeft: true}}
	b := newBackend(func() (inputSystem, error) { return s, nil }, func(time.Duration) {})
	p := pointerclick.Plan{X: 1, Y: 2, Button: "left", Smooth: true}
	if err := b.MoveClickChecked(p); !errors.Is(err, ErrOwnership) || len(s.mouseEvents) != 0 || !s.buttons[buttonLeft] {
		t.Fatalf("changed foreign-held input before refusal: %v %v", err, s.mouseEvents)
	}
	delete(s.buttons, buttonLeft)
	p.Smooth = false
	s.postMouseErrAt = 3 // move, down, failed up
	if err := b.MoveClickChecked(p); !errors.Is(err, pointerclick.ErrReleasePending) || !s.buttons[buttonLeft] {
		t.Fatalf("lost release ownership: %v %v", err, s.mouseEvents)
	}
	if err := b.Toggle("left", false); err != nil || s.buttons[buttonLeft] {
		t.Fatalf("retry release: %v", err)
	}
}
