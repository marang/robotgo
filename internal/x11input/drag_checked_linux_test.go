package x11input

import (
	"errors"
	"testing"
)

func TestCheckedDragsKeepUnrelatedHoldOnConnectionFailure(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		s := newFakeX11Server()
		backend := newFakeBackend(s, func() string { return ":fixture" })
		if err := backend.Toggle(ButtonRight, true); err != nil {
			t.Fatal(err)
		}
		s.pointerErr = errors.New("fixture query failed")
		var err error
		if smooth {
			err = backend.DragSmoothChecked(4, 5, 0, 0)
		} else {
			err = backend.Drag(4, 5, ButtonLeft)
		}
		if !errors.Is(err, s.pointerErr) || !s.buttons[ButtonRight] {
			t.Fatalf("smooth=%t drag lost unrelated hold: %v", smooth, err)
		}
		s.pointerErr = nil
		if err := backend.Toggle(ButtonRight, false); err != nil {
			t.Fatalf("smooth=%t cannot release original hold: %v", smooth, err)
		}
		if err := backend.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
