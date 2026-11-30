package darwininput

import (
	"errors"
	"testing"
	"time"
)

type endpointSystem struct {
	*fakeInputSystem
	probed                         []point
	invalid, afterMove, releaseErr error
	clip                           *point
}

func (s *endpointSystem) CheckPointerTarget(p point) error {
	s.probed = append(s.probed, p)
	return s.invalid
}

func (s *endpointSystem) PostMouse(kind uint32, p point, button uint32, count int64) error {
	if kind == eventRightMouseUp || kind == eventLeftMouseUp {
		if s.releaseErr != nil {
			return s.releaseErr
		}
	}
	if err := s.fakeInputSystem.PostMouse(kind, p, button, count); err != nil {
		return err
	}
	if kind == eventMouseMoved || kind == eventRightMouseDragged || kind == eventLeftMouseDragged {
		if s.clip != nil {
			s.location = *s.clip
		}
		s.locationErr = s.afterMove
	}
	return nil
}

func TestStrictQuartzMotionValidatesComputedDesktopTargetBeforeEffects(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*Backend) error
		want point
	}{
		{"drag", func(b *Backend) error { return b.Drag(7, -4, "right") }, point{7, -4}},
		{"drag-smooth", func(b *Backend) error { return b.DragSmoothChecked(7, -4, 0, 0) }, point{7, -4}},
		{"smooth", func(b *Backend) error { return b.MoveSmoothChecked(7, -4, false, 0, 0) }, point{7, -4}},
		{"relative", func(b *Backend) error { return b.MoveSmoothChecked(7, -4, true, 0, 0) }, point{0, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := errors.New("display gap")
			s := &endpointSystem{fakeInputSystem: &fakeInputSystem{location: point{-7, 3}, buttons: map[uint32]bool{}}, invalid: rejected}
			b := newBackend(func() (inputSystem, error) { return s, nil }, func(time.Duration) { t.Fatal("slept before admission") })
			if err := tc.run(b); !errors.Is(err, rejected) || len(s.probed) != 1 || s.probed[0] != tc.want || len(s.mouseEvents) != 0 {
				t.Fatalf("err=%v probes=%v events=%v", err, s.probed, s.mouseEvents)
			}
		})
	}
}

func TestStrictQuartzMotionCannotHideClippingWithAnUpAtTheRequestedPoint(t *testing.T) {
	clipped := point{4.5, 6}
	for _, tc := range []struct {
		name string
		run  func(*Backend) error
		up   uint32
	}{
		{"drag", func(b *Backend) error { return b.Drag(4, 6, "right") }, eventRightMouseUp},
		{"drag-smooth", func(b *Backend) error { return b.DragSmoothChecked(4, 6, 0, 0) }, eventLeftMouseUp},
		{"smooth", func(b *Backend) error { return b.MoveSmoothChecked(4, 6, false, 0, 0) }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &endpointSystem{fakeInputSystem: &fakeInputSystem{buttons: map[uint32]bool{}}, clip: &clipped}
			b := newBackend(func() (inputSystem, error) { return s, nil }, func(time.Duration) {})
			if err := tc.run(b); err == nil || errors.Is(err, ErrDragReleasePending) || s.location != clipped {
				t.Fatalf("clipped operation err=%v final=%v", err, s.location)
			}
			if tc.up != 0 {
				last := s.mouseEvents[len(s.mouseEvents)-1]
				if last.eventType != tc.up || last.location != clipped || s.buttons[last.button] {
					t.Fatal(last)
				}
			}
		})
	}

	observe, up := errors.New("cursor query failed"), errors.New("release rejected")
	s := &endpointSystem{fakeInputSystem: &fakeInputSystem{buttons: map[uint32]bool{}}, afterMove: observe, releaseErr: up}
	b := newBackend(func() (inputSystem, error) { return s, nil }, func(time.Duration) {})
	err := b.Drag(4, 6, "right")
	if !errors.Is(err, observe) || !errors.Is(err, up) || !errors.Is(err, ErrDragReleasePending) || !s.buttons[buttonRight] {
		t.Fatalf("lost endpoint or release failure: %v", err)
	}
	s.locationErr, s.releaseErr = nil, nil
	if err := b.Toggle("right", false); err != nil || s.buttons[buttonRight] {
		t.Fatalf("cannot retry release: %v", err)
	}
}
