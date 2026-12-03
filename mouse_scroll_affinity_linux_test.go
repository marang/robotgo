//go:build linux

package robotgo

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	inputportal "go.izoone.com/robotgo/input/portal"
)

type observedScrollSession struct {
	*fakeHighLevelPortalSession
	after func(inputportal.PointerAxis) error
}

func (s *observedScrollSession) PointerAxisDiscrete(ctx context.Context, axis inputportal.PointerAxis, steps int32) error {
	if err := s.fakeHighLevelPortalSession.PointerAxisDiscrete(ctx, axis, steps); err != nil {
		return err
	}
	return s.after(axis)
}

func installScrollSession(t *testing.T, after func(inputportal.PointerAxis) error) *observedScrollSession {
	t.Helper()
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("WAYLAND_DISPLAY", "missing-private-scroll-socket")
	t.Setenv("WAYLAND_SOCKET", "")
	if err := os.Unsetenv("WAYLAND_SOCKET"); err != nil {
		t.Fatal(err)
	}
	base := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	s := &observedScrollSession{base, after}
	remoteDesktopInputState.Lock()
	remoteDesktopInputState.session = s
	remoteDesktopInputState.Unlock()
	t.Cleanup(func() {
		remoteDesktopInputState.Lock()
		if remoteDesktopInputState.session == s {
			remoteDesktopInputState.session = base
		}
		remoteDesktopInputState.Unlock()
	})
	return s
}

func TestCheckedScrollStopsBeforeSecondPortalAxisOnTargetChange(t *testing.T) {
	s := installScrollSession(t, func(axis inputportal.PointerAxis) error {
		if axis == inputportal.PointerAxisHorizontal {
			return os.Setenv("WAYLAND_DISPLAY", "different-private-scroll-socket")
		}
		return nil
	})
	if err := ScrollRelativeE(2, 3, 0); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("changed target: %v", err)
	}
	if events, _ := s.snapshot(); !slices.Equal(events, []string{"axis:1:-2"}) {
		t.Fatal(events)
	}
}

func TestCheckedSmoothScrollCloseCancelsIntervalWithoutReplay(t *testing.T) {
	first := make(chan struct{}, 1)
	s := installScrollSession(t, func(inputportal.PointerAxis) error {
		select {
		case first <- struct{}{}:
		default:
		}
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- ScrollSmoothE(1, 2, 400) }()
	select {
	case <-first:
	case <-time.After(2 * time.Second):
		t.Fatal("no first wheel event")
	}
	if err := CloseRemoteDesktopInput(); err != nil {
		t.Fatal(err)
	}
	next := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupted scroll = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("portal scroll ignored close")
	}
	if events, _ := s.snapshot(); !slices.Equal(events, []string{"axis:0:-1"}) {
		t.Fatal(events)
	}
	if events, _ := next.snapshot(); len(events) != 0 {
		t.Fatal(events)
	}
}

func TestCheckedScrollPartialPortalErrorIsNotReplayed(t *testing.T) {
	refused := errors.New("synthetic vertical wheel refusal")
	s := installScrollSession(t, func(axis inputportal.PointerAxis) error {
		if axis == inputportal.PointerAxisVertical {
			return refused
		}
		return nil
	})
	if err := ScrollSmoothE(2, 3, 0, -1); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if got, _ := s.snapshot(); !slices.Equal(got, []string{"axis:1:1", "axis:0:-2"}) {
		t.Fatal(got)
	}
}

func TestCheckedScrollRefusesReplacementPortalGeneration(t *testing.T) {
	installScrollSession(t, func(inputportal.PointerAxis) error { return nil })
	route := scrollSelector(DisplayServerWayland)
	old := currentScrollPortalReceipt(route)
	next := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	p := checkedScrollRequest{x: 1, y: 2, repetitions: 1}
	if used, err := p.tryPortal(route, old); !used || !errors.Is(err, ErrInputOwnership) {
		t.Fatalf("replacement admitted = %v,%v", used, err)
	}
	if got, _ := next.snapshot(); len(got) != 0 {
		t.Fatal(got)
	}
}
