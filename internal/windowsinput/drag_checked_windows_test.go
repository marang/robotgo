//go:build windows

package windowsinput

import (
	"errors"
	"testing"
	"time"
)

var checkedWindowsDrags = []struct {
	name, button string
	key          uint16
	down, up     uint32
	run          func(*Backend) error
}{
	{"immediate right", "right", vkRButton, mouseEventRightDown, mouseEventRightUp,
		func(b *Backend) error { return b.Drag(31, -8, "right") }},
	{"immediate middle", "center", vkMButton, mouseEventMiddleDown, mouseEventMiddleUp,
		func(b *Backend) error { return b.Drag(31, -8, "center") }},
	{"smooth left", "left", vkLButton, mouseEventLeftDown, mouseEventLeftUp,
		func(b *Backend) error { return b.DragSmoothChecked(31, -8, 0, 0) }},
}

func TestCheckedWindowsDragPreflightsBeforePress(t *testing.T) {
	for _, sample := range checkedWindowsDrags {
		t.Run(sample.name, func(t *testing.T) {
			clip := errors.New("outside synthetic clip")
			system := &dragObservationSystem{fakeSystem: &fakeSystem{targetErr: clip, down: make(map[uint16]bool)}}
			var slept []time.Duration
			b := newBackend(system, func(d time.Duration) { slept = append(slept, d) })
			if err := sample.run(b); !errors.Is(err, clip) {
				t.Fatalf("unreachable target: %v", err)
			}
			if len(system.targets) != 1 || system.targets[0] != [2]int32{31, -8} {
				t.Fatalf("preflight used incorrect target: %v", system.targets)
			}
			system.targetErr = nil
			system.down[sample.key] = true
			if err := sample.run(b); !errors.Is(err, ErrOwnership) || errors.Is(err, ErrDragReleasePending) {
				t.Fatalf("foreign physical button: %v", err)
			}
			if len(system.sends) != 0 || len(system.positions) != 0 || len(slept) != 0 {
				t.Fatal("failed preflight sent input or waited")
			}
		})
	}
}

type dragObservationSystem struct {
	*fakeSystem
	afterMoveErr error
	observedHeld bool
	targets      [][2]int32
}

func (s *dragObservationSystem) CheckPointerTarget(x, y int32) error {
	s.targets = append(s.targets, [2]int32{x, y})
	return s.fakeSystem.CheckPointerTarget(x, y)
}

func (s *dragObservationSystem) CursorPosition() (int32, int32, error) {
	if len(s.positions) != 0 && len(s.sends) == 1 {
		s.observedHeld = true
		if s.afterMoveErr != nil {
			return 0, 0, s.afterMoveErr
		}
	}
	return s.fakeSystem.CursorPosition()
}

func requireWindowsDragFlags(t *testing.T, s *fakeSystem, flags ...uint32) {
	t.Helper()
	if len(s.sends) != len(flags) {
		t.Fatalf("got %d input batches, want %d", len(s.sends), len(flags))
	}
	for i, flag := range flags {
		if got := s.sends[i]; len(got) != 1 || got[0].Payload.Flags != flag {
			t.Fatalf("input batch %d = %+v, want one flag %#x", i, got, flag)
		}
	}
}

func TestCheckedWindowsDragConfirmsRequestedEndpoint(t *testing.T) {
	for _, sample := range checkedWindowsDrags {
		t.Run(sample.name, func(t *testing.T) {
			s := &dragObservationSystem{fakeSystem: &fakeSystem{}}
			b := newBackend(s, func(time.Duration) {})
			if err := sample.run(b); err != nil || !s.observedHeld || s.x != 31 || s.y != -8 {
				t.Fatalf("verified endpoint: (%d,%d), observed while held=%t, err=%v", s.x, s.y, s.observedHeld, err)
			}
			requireWindowsDragFlags(t, s.fakeSystem, sample.down, sample.up)
		})
	}
}

func TestLegacyWindowsDragSmoothKeepsSubmissionSemantics(t *testing.T) {
	s := &dragObservationSystem{fakeSystem: &fakeSystem{targetErr: errors.New("confined"), clipped: true}}
	var sleeps []time.Duration
	b := newBackend(s, func(d time.Duration) { sleeps = append(sleeps, d) })
	if err := b.DragSmooth(31, -8, 0, 0); err != nil {
		t.Fatal(err)
	}
	if len(s.targets) != 0 || s.observedHeld || len(s.positions) == 0 || len(sleeps) != 1 || sleeps[0] != dragStartDelay {
		t.Fatal("legacy smooth drag changed its preparation, delay or submission")
	}
	requireWindowsDragFlags(t, s.fakeSystem, mouseEventLeftDown, mouseEventLeftUp)
}

func TestCheckedWindowsDragRejectsClampingAndReleasesOnlyItsButton(t *testing.T) {
	for _, sample := range checkedWindowsDrags {
		t.Run(sample.name, func(t *testing.T) {
			s := &dragObservationSystem{fakeSystem: &fakeSystem{clipped: true}}
			b := newBackend(s, func(time.Duration) {})
			other, otherUp := "left", uint32(mouseEventLeftUp)
			if sample.key == vkLButton {
				other, otherUp = "right", mouseEventRightUp
			}
			if err := b.Toggle(other, true); err != nil {
				t.Fatal(err)
			}
			s.sends = nil
			err := sample.run(b)
			if err == nil || errors.Is(err, ErrDragReleasePending) || !s.observedHeld {
				t.Fatalf("clamped endpoint: err=%v, observed while held=%t", err, s.observedHeld)
			}
			requireWindowsDragFlags(t, s.fakeSystem, sample.down, sample.up)
			if err := b.Toggle(sample.button, false); !errors.Is(err, ErrOwnership) {
				t.Fatalf("already released drag: %v", err)
			}
			if err := b.Toggle(other, false); err != nil {
				t.Fatalf("unrelated hold lost: %v", err)
			}
			requireWindowsDragFlags(t, s.fakeSystem, sample.down, sample.up, otherUp)
		})
	}
}

func TestCheckedWindowsDragJoinsEndpointAndRetryableReleaseFailure(t *testing.T) {
	for _, sample := range checkedWindowsDrags {
		t.Run(sample.name, func(t *testing.T) {
			observeErr, releaseErr := errors.New("endpoint unavailable"), errors.New("release unavailable")
			s := &dragObservationSystem{fakeSystem: &fakeSystem{sendPlan: []sendResult{
				{inserted: 1}, {err: releaseErr},
			}}, afterMoveErr: observeErr}
			b := newBackend(s, func(time.Duration) {})
			err := sample.run(b)
			if !errors.Is(err, observeErr) || !errors.Is(err, releaseErr) || !errors.Is(err, ErrDragReleasePending) {
				t.Fatalf("lost endpoint/release error or retry status: %v", err)
			}
			if err := sample.run(b); !errors.Is(err, ErrOwnership) {
				t.Fatalf("new drag overwrote retained hold: %v", err)
			}
			if err := b.Toggle(sample.button, false); err != nil {
				t.Fatalf("retry release: %v", err)
			}
			requireWindowsDragFlags(t, s.fakeSystem, sample.down, sample.up, sample.up)
		})
	}
}
