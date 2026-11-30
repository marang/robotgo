//go:build windows

package windowsinput

import (
	"errors"
	"testing"
	"time"

	"go.izoone.com/robotgo/internal/pointerclick"
)

func TestCheckedWindowsClickRejectsOffMonitorOrClampedTarget(t *testing.T) {
	for _, s := range []*fakeSystem{{targetErr: errors.New("off monitor")}, {clipped: true}} {
		b := newFakeBackend(s, nil)
		if err := b.MoveClickChecked(pointerclick.Plan{X: 18, Y: 26, Button: "left"}); err == nil || len(s.sends) != 0 {
			t.Fatalf("invalid target accepted: err=%v sends=%d", err, len(s.sends))
		}
		if s.targetErr != nil && len(s.positions) != 0 {
			t.Fatal("moved before target validation")
		}
	}
}

func TestCheckedWindowsClickStopsBeforeDisplacedSecondPulse(t *testing.T) {
	s := &fakeSystem{}
	b := newFakeBackend(s, nil)
	b.sleep = func(delay time.Duration) {
		if delay == doubleClickGap {
			s.x++
		}
	}
	if err := b.MoveClickChecked(pointerclick.Plan{X: 18, Y: 26, Button: "left", Double: true}); err == nil {
		t.Fatal("reported double click despite cursor displacement")
	}
	if len(s.sends) != 1 || len(s.sends[0]) != 2 || s.sends[0][0].Payload.Flags != mouseEventLeftDown || s.sends[0][1].Payload.Flags != mouseEventLeftUp {
		t.Fatalf("expected only the first balanced button pulse, got %v", s.sends)
	}
}

func TestCheckedWindowsClickKeepsPartialReleaseOwned(t *testing.T) {
	failed := errors.New("mock rejected release")
	s := &fakeSystem{sendPlan: []sendResult{{1, failed}, {0, failed}}}
	b := newFakeBackend(s, nil)
	if err := b.MoveClickChecked(pointerclick.Plan{X: 1, Y: 1, Button: "right"}); !errors.Is(err, pointerclick.ErrReleasePending) || !errors.Is(err, failed) {
		t.Fatalf("lost release error or ownership: %v", err)
	}
	if err := b.Toggle("right", false); err != nil {
		t.Fatalf("unrecoverable owned press: %v", err)
	}
}
