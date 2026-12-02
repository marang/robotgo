//go:build linux

package robotgo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	inputportal "go.izoone.com/robotgo/input/portal"
)

type recoveryPortalDevice struct {
	*failingPortalClick
	beforeUp func(context.Context)
}

func (s *recoveryPortalDevice) PointerButton(ctx context.Context, button int32, down bool) error {
	if !down && s.beforeUp != nil {
		s.beforeUp(ctx)
	}
	return s.failingPortalClick.PointerButton(ctx, button, down)
}

func checkedClickRecoveryDevice(t *testing.T) func() *recoveryPortalDevice {
	t.Helper()
	t.Setenv(envDisplay, "")
	t.Setenv(envWaylandDisplay, "missing-private-click-recovery-socket")
	t.Setenv(checkedPointerRuntimeDir, t.TempDir())
	t.Setenv(checkedPointerSessionType, "")
	t.Setenv(checkedPointerWaylandSocket, "")
	if err := os.Unsetenv(checkedPointerWaylandSocket); err != nil {
		t.Fatal(err)
	}
	originalOpen := remoteDesktopInputOpen
	t.Cleanup(func() {
		_ = CloseRemoteDesktopInput()
		remoteDesktopInputOpen = originalOpen
	})
	return func() *recoveryPortalDevice {
		t.Helper()
		s := &recoveryPortalDevice{failingPortalClick: &failingPortalClick{fakeHighLevelPortalSession: &fakeHighLevelPortalSession{
			devices: inputportal.DevicePointer,
			streams: []inputportal.Stream{{NodeID: 17, HasPosition: true, HasSize: true, Size: inputportal.Size{Width: 32, Height: 16}}},
		}}}
		remoteDesktopInputOpen = func(context.Context, inputportal.OpenOptions) (remoteDesktopInputSession, error) { return s, nil }
		if err := StartRemoteDesktopInput(t.Context(), RemoteDesktopPointer); err != nil {
			t.Fatal(err)
		}
		return s
	}
}

func TestCheckedPortalClickPendingReleaseUsesOriginalDevice(t *testing.T) {
	const child = "ROBOTGO_TEST_PORTAL_RECOVERY_CHILD=1"
	if os.Getenv("ROBOTGO_TEST_PORTAL_RECOVERY_CHILD") != "1" {
		// A prior test can leave CGO's process-wide X11 connection open.
		// Changing DISPLAY does not detach it. Test the public input path in
		// a fresh process with no inherited session or display endpoints.
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = []string{child, "LANG=C", "TMPDIR=" + t.TempDir()}
		output, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(output), "--- PASS: "+t.Name()+" (") {
			t.Fatalf("isolated portal recovery: %v\n%s", err, output)
		}
		return
	}

	open := checkedClickRecoveryDevice(t)
	s := open()
	if err := MouseDown("right"); err != nil {
		t.Fatal(err)
	}
	replyLost := errors.New("fixture: release reply lost")
	s.upErr = replyLost
	if err := MoveClickE(3, 5); !errors.Is(err, ErrInputReleasePending) || !errors.Is(err, replyLost) {
		t.Fatalf("click: %v", err)
	}
	for _, action := range []func() error{
		func() error { return MouseDown("left") }, func() error { return ClickImmediateE("left") }, func() error { return DragE(3, 5) },
	} {
		if err := action(); !errors.Is(err, ErrInputOwnership) {
			t.Errorf("intervening press: %v", err)
		}
	}
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envDisplay, "invalid-fixture-not-an-X11-address")
	// A legacy click on a different native endpoint must reach that backend.
	// This deliberately invalid display cannot open; a portal ownership error
	// would instead indicate the operation was blocked before dispatch.
	if err := ClickImmediateE("left"); err == nil || errors.Is(err, ErrInputOwnership) {
		t.Errorf("legacy X11 click: %v", err)
	}
	if err := MouseUp("left"); !errors.Is(err, ErrInputReleasePending) || !errors.Is(err, replyLost) {
		t.Errorf("failed retry: %v", err)
	}
	s.upErr = nil
	if err := MouseUp("left"); err != nil {
		t.Errorf("confirmed retry: %v", err)
	}
	t.Setenv(envDisplay, "")
	t.Setenv(envWaylandDisplay, "missing-private-click-recovery-socket")
	if err := MouseUp("right"); err != nil {
		t.Errorf("unrelated release: %v", err)
	}
	events, closed := s.snapshot()
	want := []string{"button:273:true", "absolute:17:3:5", "absolute:17:3:5", "button:272:true", "button:272:false", "button:272:false", "button:272:false", "button:273:false"}
	if closed != 0 || !slices.Equal(events, want) {
		t.Fatalf("closed=%d events=%v; want %v", closed, events, want)
	}
}

func TestCheckedPortalClickRetiredDeviceIsNotRetryable(t *testing.T) {
	for _, name := range []string{"initial release", "retried release"} {
		t.Run(name, func(t *testing.T) {
			open := checkedClickRecoveryDevice(t)
			old := open()
			done := make(chan struct{})
			old.done = done
			transportErr := errors.New("fixture: notification failed")
			old.upErr = transportErr
			release := func() error { return MoveClickE(3, 5) }
			if name == "retried release" {
				if err := release(); !errors.Is(err, ErrInputReleasePending) {
					t.Fatalf("original device is still open: %v", err)
				}
				release = func() error { return MouseUp("left") }
			}
			old.beforeUp = func(context.Context) { close(done) }
			if err := release(); !errors.Is(err, transportErr) ||
				!errors.Is(err, inputportal.ErrClosed) || errors.Is(err, ErrInputReleasePending) {
				t.Fatalf("release on retired device: %v", err)
			}
			next := open()
			if err := MouseUp("left"); !errors.Is(err, ErrInputOwnership) {
				t.Fatalf("stale release after replacement: %v", err)
			}
			if events, _ := next.snapshot(); len(events) != 0 {
				t.Fatalf("replacement received stale input: %v", events)
			}
		})
	}
}

func TestCheckedPortalClickStaleReleaseNeverReachesReplacement(t *testing.T) {
	open := checkedClickRecoveryDevice(t)
	old := open()
	old.upErr = errors.New("fixture: uncertain release")
	if err := MoveClickE(3, 5); !errors.Is(err, ErrInputReleasePending) {
		t.Fatal(err)
	}
	if err := CloseRemoteDesktopInput(); err != nil {
		t.Fatal(err)
	}
	if err := MouseUp("left"); !errors.Is(err, ErrInputOwnership) {
		t.Errorf("stale up after explicit close: %v", err)
	}
	next := open()
	for range 2 {
		if err := MouseUp("left"); !errors.Is(err, ErrInputOwnership) {
			t.Errorf("stale up: %v", err)
		}
	}
	if err := MoveClickE(7, 8); err != nil {
		t.Fatal(err)
	}
	if err := MouseUp("left"); !errors.Is(err, ErrInputOwnership) {
		t.Errorf("stale up after balanced click: %v", err)
	}
	if err := MouseDown("left"); err != nil {
		t.Fatal(err)
	}
	if err := MouseUp("left"); err != nil {
		t.Fatal(err)
	}
	want := []string{"absolute:17:7:8", "absolute:17:7:8", "button:272:true", "button:272:false", "button:272:true", "button:272:false"}
	if events, closed := next.snapshot(); closed != 0 || !slices.Equal(events, want) {
		t.Fatalf("replacement closed=%d events=%v", closed, events)
	}
}

func TestCheckedPortalClickRetryCanceledByExplicitClose(t *testing.T) {
	open := checkedClickRecoveryDevice(t)
	old := open()
	old.upErr = errors.New("fixture: release reply lost")
	if err := MoveClickE(3, 5); !errors.Is(err, ErrInputReleasePending) {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	old.beforeUp = func(ctx context.Context) { close(entered); <-ctx.Done() }
	result := make(chan error, 1)
	go func() { result <- MouseUp("left") }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("original device did not receive the retry")
	}
	if err := CloseRemoteDesktopInput(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, context.Canceled) || !errors.Is(err, ErrInputReleasePending) {
		t.Fatalf("interrupted retry: %v", err)
	}
	next := open()
	if err := MouseUp("left"); !errors.Is(err, ErrInputOwnership) {
		t.Errorf("stale canceled retry: %v", err)
	}
	if events, _ := next.snapshot(); len(events) != 0 {
		t.Errorf("replacement received stale input: %v", events)
	}
	// A new explicit hold on this device supersedes the stale receipt.
	if err := MouseDown("left"); err != nil {
		t.Fatal(err)
	}
	if err := MouseUp("left"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckedPortalClickIgnoresReplacedOrdinaryHold(t *testing.T) {
	open := checkedClickRecoveryDevice(t)
	old := open()
	if err := MouseDown("right"); err != nil {
		t.Fatal(err)
	}
	next := open()
	if err := DragE(3, 5, "right"); err == nil || errors.Is(err, ErrInputOwnership) {
		t.Errorf("unavailable drag still owned by prior session: %v", err)
	}
	if err := MoveClickE(3, 5, "right"); err != nil {
		t.Errorf("new click: %v", err)
	}
	if events, closed := old.snapshot(); closed != 1 || !slices.Equal(events, []string{"button:273:true"}) {
		t.Errorf("old closed=%d events=%v", closed, events)
	}
	want := []string{"absolute:17:3:5", "absolute:17:3:5", "button:273:true", "button:273:false"}
	if events, _ := next.snapshot(); !slices.Equal(events, want) {
		t.Fatalf("new device events=%v", events)
	}
}
