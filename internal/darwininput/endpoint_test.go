package darwininput

import (
	"errors"
	"testing"
	"time"
)

type endpointSystem struct {
	*fakeInputSystem
	probed  []point
	invalid error
	observe func(int) (point, error)
	samples int
}

func (s *endpointSystem) CheckPointerTarget(p point) error {
	s.probed = append(s.probed, p)
	return s.invalid
}

func (s *endpointSystem) CursorPosition() (point, error) {
	if len(s.mouseEvents) > 0 && s.observe != nil {
		s.samples++
		return s.observe(s.samples)
	}
	return s.fakeInputSystem.CursorPosition()
}

func TestStrictQuartzMotionValidatesComputedDesktopTargetBeforeEffects(t *testing.T) {
	for _, tc := range []struct {
		name     string
		relative bool
		want     point
	}{
		{"absolute", false, point{7, -4}},
		{"relative", true, point{0, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rejected := errors.New("display gap")
			s := &endpointSystem{fakeInputSystem: &fakeInputSystem{location: point{-7, 3}}, invalid: rejected}
			b := newBackend(func() (inputSystem, error) { return s, nil }, func(time.Duration) { t.Fatal("slept before admission") })
			if err := b.MoveSmoothChecked(7, -4, tc.relative, 0, 0); !errors.Is(err, rejected) || len(s.probed) != 1 || s.probed[0] != tc.want || len(s.mouseEvents) != 0 {
				t.Fatalf("err=%v probes=%v events=%v", err, s.probed, s.mouseEvents)
			}
		})
	}
}

func TestCheckedQuartzWaitsForObservationWithoutReposting(t *testing.T) {
	target := point{4, 6}
	queryErr := errors.New("cursor query failed")
	for _, tc := range []struct {
		name      string
		observe   func(int) (point, error)
		samples   int
		succeeded bool
		cause     error
	}{
		{"ready", func(int) (point, error) { return target, nil }, 1, true, nil},
		{"stale once", func(n int) (point, error) {
			if n == 1 {
				return point{3, 6}, nil
			}
			return target, nil
		}, 2, true, nil},
		{"clipped fraction", func(int) (point, error) { return point{4.5, 6}, nil }, 20, false, nil},
		{"query failure", func(int) (point, error) { return point{}, queryErr }, 1, false, queryErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &endpointSystem{fakeInputSystem: &fakeInputSystem{location: point{3, 6}}, observe: tc.observe}
			waits := 0
			b := newBackend(func() (inputSystem, error) { return s, nil }, func(d time.Duration) {
				if d != 10*time.Millisecond {
					t.Fatalf("unexpected observation delay: %v", d)
				}
				waits++
			})
			err := b.MoveSmoothChecked(4, 6, false, 0, 0)
			if (err == nil) != tc.succeeded || (tc.cause != nil && !errors.Is(err, tc.cause)) ||
				s.samples != tc.samples || waits != tc.samples-1 || s.postMouseCalls != 1 {
				t.Fatalf("err=%v samples=%d waits=%d posts=%d", err, s.samples, waits, s.postMouseCalls)
			}
		})
	}
}
