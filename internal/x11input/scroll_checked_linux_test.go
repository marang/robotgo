//go:build linux

package x11input

import (
	"errors"
	"testing"
	"time"
)

func closeCheckedTestBackend(t *testing.T, b *Backend) {
	t.Helper()
	if err := b.Close(); err != nil {
		t.Errorf("close synthetic X11 connection: %v", err)
	}
}

func TestCheckedScrollRejectsRemapOnFirstConnection(t *testing.T) {
	for _, priorHold := range []bool{false, true} {
		s := newFakeX11Server()
		b := newFakeBackend(s, func() string { return ":synthetic" })
		if priorHold {
			if err := b.Toggle(ButtonRight, true); err != nil {
				t.Fatal(err)
			}
		}
		s.remapped = x11ButtonWheelUp
		before := s.buttonPresses
		err := b.ScrollChecked(0, 1, ":synthetic", func() error { return nil }, func(send func() error) error { return send() })
		if !errors.Is(err, ErrUnsupported) || s.buttonPresses != before || s.buttons[ButtonRight] != priorHold {
			t.Errorf("isolated=%v err=%v presses=%d before=%d held=%v", priorHold, err, s.buttonPresses, before, s.buttons)
		}
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckedScrollIsolatedPulseStopsWhenOriginalCloses(t *testing.T) {
	s := newFakeX11Server()
	b := newFakeBackend(s, func() string { return ":synthetic" })
	defer closeCheckedTestBackend(t, b)
	if err := b.Toggle(ButtonRight, true); err != nil {
		t.Fatal(err)
	}
	err := b.ScrollChecked(0, 1, ":synthetic", func() error { return nil }, func(send func() error) error {
		if err := send(); err != nil {
			return err
		}
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
		if err := b.MouseReady(); err != nil {
			t.Fatal(err)
		}
		return send()
	})
	if !errors.Is(err, ErrUnsupported) || s.buttonPresses != 2 {
		t.Fatalf("isolated scroll after original rebind: err=%v presses=%d", err, s.buttonPresses)
	}
}

func TestCheckedDragDoesNotReleaseRemappedPhysicalButton(t *testing.T) {
	s := newFakeX11Server()
	b := newFakeBackend(s, func() string { return ":owned" })
	defer closeCheckedTestBackend(t, b)
	if err := b.Toggle(ButtonRight, true); err != nil {
		t.Fatal(err)
	}
	b.config.Sleep = func(time.Duration) {
		s.mu.Lock()
		// Model an outside client releasing, remapping and reacquiring it.
		if s.buttons[ButtonLeft] {
			s.remapped = ButtonLeft
		}
		s.mu.Unlock()
	}
	if err := b.DragSmoothChecked(20, 15, 0, 0); !errors.Is(err, ErrOwnership) {
		t.Fatalf("lost original hold: %v", err)
	}
	if !s.buttons[ButtonLeft] || !s.buttons[ButtonRight] {
		t.Fatalf("released foreign remap or unrelated original hold: %v", s.buttons)
	}
}

func TestCheckedScrollRetainsTargetAndLeavesOtherHolds(t *testing.T) {
	for _, mode := range []string{"selector changed", "isolated transport error", "stale retained display", "connection replaced", "success"} {
		t.Run(mode, func(t *testing.T) {
			server := newFakeX11Server()
			display := ":synthetic"
			b := newFakeBackend(server, func() string { return display })
			defer closeCheckedTestBackend(t, b)
			held := mode != "connection replaced"
			if held {
				if err := b.Toggle(ButtonRight, true); err != nil {
					t.Fatal(err)
				}
			}
			wanted := display
			if mode == "stale retained display" {
				display = ":other"
				wanted = display
			}
			check := func() error {
				if display != wanted {
					return ErrUnsupported
				}
				return nil
			}
			broken := errors.New("synthetic transport failed")
			err := b.ScrollChecked(0, 1, wanted, check, func(send func() error) error {
				if err := send(); err != nil {
					return err
				}
				switch mode {
				case "selector changed":
					display = ":other"
				case "isolated transport error":
					server.grabErr = broken
				case "connection replaced":
					if err := b.Close(); err != nil {
						t.Fatal(err)
					}
					if err := b.MouseReady(); err != nil {
						t.Fatal(err)
					}
				}
				return send()
			})
			presses := 1
			if held {
				presses++
			}
			switch mode {
			case "success":
				presses++
				if err != nil {
					t.Fatal(err)
				}
			case "stale retained display":
				presses--
				if !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
			case "isolated transport error":
				if !errors.Is(err, broken) {
					t.Fatal(err)
				}
			default:
				if !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
			}
			if server.buttonPresses != presses || server.buttons[ButtonRight] != held {
				t.Fatalf("presses=%d holds=%v", server.buttonPresses, server.buttons)
			}
			connections := 2
			if mode == "stale retained display" {
				connections = 1
			}
			if len(server.connections) != connections {
				t.Fatalf("opened %d connections, want %d", len(server.connections), connections)
			}
			display, server.grabErr = ":synthetic", nil
			if held {
				if err := b.Toggle(ButtonRight, false); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
