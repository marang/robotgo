package robotgo

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"
	"time"

	inputportal "go.izoone.com/robotgo/input/portal"
)

type failingPortalClick struct {
	*fakeHighLevelPortalSession
	moveErr, downErr, upErr error
}

// All state belongs to this synthetic portal device. Perturb its position
// after the initial motion and each release, as another input source might.
type perturbedPortalClick struct {
	*fakeHighLevelPortalSession
	moves, failAt, closeAt int
	x, y                   float64
	moveErr                error
	pressedAt              [][2]float64
}

func (s *perturbedPortalClick) PointerMotionAbsolute(ctx context.Context, node uint32, x, y float64) error {
	if err := s.fakeHighLevelPortalSession.PointerMotionAbsolute(ctx, node, x, y); err != nil {
		return err
	}
	s.moves++
	if s.moves == s.failAt {
		return s.moveErr
	}
	s.x, s.y = x, y
	if s.moves == 1 {
		s.x, s.y = 31, 32
	}
	if s.moves == s.closeAt {
		close(s.done)
	}
	return nil
}

func (s *perturbedPortalClick) PointerButton(ctx context.Context, button int32, down bool) error {
	if down {
		s.pressedAt = append(s.pressedAt, [2]float64{s.x, s.y})
	} else {
		s.x, s.y = 41, 42
	}
	return s.fakeHighLevelPortalSession.PointerButton(ctx, button, down)
}

func TestCheckedPortalClickReassertsTargetForEachPress(t *testing.T) {
	moveErr := errors.New("fixture: target reassertion refused")
	target := [2]float64{7, 8}
	for _, tc := range []struct {
		name            string
		failAt, closeAt int
		wantErr         error
		want            [][2]float64
	}{
		{"perturbed-double", 0, 0, nil, [][2]float64{target, target}},
		{"first-reassertion-fails", 2, 0, moveErr, nil},
		{"second-reassertion-fails", 3, 0, moveErr, [][2]float64{target}},
		{"close-on-second-reassertion", 0, 3, inputportal.ErrClosed, [][2]float64{target}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
			f.done = make(chan struct{})
			f.streams = []inputportal.Stream{{NodeID: 17, HasPosition: true, Size: inputportal.Size{Width: 64, Height: 64}, HasSize: true}}
			s := &perturbedPortalClick{fakeHighLevelPortalSession: f, failAt: tc.failAt, closeAt: tc.closeAt, moveErr: moveErr}
			remoteDesktopInputState.Lock()
			remoteDesktopInputState.session = s
			remoteDesktopInputState.Unlock()
			t.Cleanup(func() {
				remoteDesktopInputState.Lock()
				remoteDesktopInputState.session = f
				remoteDesktopInputState.Unlock()
			})
			used, err := (checkedClickPlan{x: 7, y: 8, button: "left", double: true}).tryPortal(false)
			if !used || !errors.Is(err, tc.wantErr) || !slices.Equal(s.pressedAt, tc.want) {
				t.Fatalf("used=%t, err=%v, presses at %v; want %v, %v", used, err, s.pressedAt, tc.wantErr, tc.want)
			}
			events, _ := f.snapshot()
			var up int
			for _, e := range events {
				if e == "button:272:false" {
					up++
				}
			}
			if up != len(tc.want) {
				t.Fatalf("unbalanced releases: %v", events)
			}
		})
	}
}

func TestCheckedPortalClickRequiresUnambiguousStreamBounds(t *testing.T) {
	left := inputportal.Stream{NodeID: 11, Position: inputportal.Point{X: -10}, HasPosition: true,
		Size: inputportal.Size{Width: 10, Height: 6}, HasSize: true}
	right := left
	right.NodeID, right.Position.X = 12, 0
	unknown := left
	unknown.HasPosition = false
	for _, tc := range []struct {
		name    string
		streams []inputportal.Stream
		x, y    int
		want    []string
	}{
		{"negative-output", []inputportal.Stream{left, right}, -1, 0, []string{"absolute:11:9:0", "absolute:11:9:0", "button:272:true", "button:272:false"}},
		{"right-edge-exclusive", []inputportal.Stream{left}, 0, 0, nil},
		{"bottom-edge-exclusive", []inputportal.Stream{left}, -1, 6, nil},
		{"unknown-origin", []inputportal.Stream{unknown}, 1, 2, nil},
		{"ambiguous-output", []inputportal.Stream{left, left}, -1, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
			f.streams = tc.streams
			used, err := (checkedClickPlan{x: tc.x, y: tc.y, button: "left"}).tryPortal(false)
			events, _ := f.snapshot()
			if !used || (err == nil) != (tc.want != nil) || err != nil && !errors.Is(err, inputportal.ErrStreamNotFound) || !slices.Equal(events, tc.want) {
				t.Fatalf("used=%t events=%v err=%v; want %v", used, events, err, tc.want)
			}
		})
	}
}

type observedPortalMotion struct {
	*fakeHighLevelPortalSession
	moved chan struct{}
}

func (s *observedPortalMotion) PointerMotionAbsolute(ctx context.Context, id uint32, x, y float64) error {
	err := s.fakeHighLevelPortalSession.PointerMotionAbsolute(ctx, id, x, y)
	close(s.moved)
	return err
}

func TestCheckedPortalClickCloseBetweenMoveAndClick(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux portal session")
	}
	t.Setenv("WAYLAND_DISPLAY", "fixture")
	streams := []inputportal.Stream{{NodeID: 17, HasPosition: true, Size: inputportal.Size{Width: 64, Height: 64}, HasSize: true}}
	first := &observedPortalMotion{&fakeHighLevelPortalSession{devices: inputportal.DevicePointer, streams: streams}, make(chan struct{})}
	next := &fakeHighLevelPortalSession{devices: inputportal.DevicePointer, streams: streams}
	var selected remoteDesktopInputSession = first
	oldOpen := remoteDesktopInputOpen
	remoteDesktopInputOpen = func(context.Context, inputportal.OpenOptions) (remoteDesktopInputSession, error) {
		return selected, nil
	}
	t.Cleanup(func() {
		_ = CloseRemoteDesktopInput()
		remoteDesktopInputOpen = oldOpen
	})
	if err := StartRemoteDesktopInput(t.Context(), RemoteDesktopPointer); err != nil {
		t.Fatal(err)
	}
	// The first device also holds the right button. Neither the checked click
	// nor closing its session should dispatch an up to the replacement.
	if _, err := withRemoteDesktopInput(inputportal.DevicePointer, func(s remoteDesktopInputSession) error {
		return s.PointerButton(t.Context(), 273, true)
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := (checkedClickPlan{x: 7, y: 8, button: "left", delay: 5000}).tryPortal(false)
		done <- err
	}()
	select {
	case <-first.moved:
	case <-time.After(2 * time.Second):
		t.Fatal("first device never received the move")
	}
	if err := CloseRemoteDesktopInput(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted click = %v; want cancellation", err)
	}
	if events, closed := first.snapshot(); closed != 1 || !slices.Equal(events, []string{"button:273:true", "absolute:17:7:8"}) {
		t.Fatalf("closed=%d first events=%v; no click or unrelated release expected", closed, events)
	}
	selected = next
	if err := StartRemoteDesktopInput(t.Context(), RemoteDesktopPointer); err != nil {
		t.Fatal(err)
	}
	if events, _ := next.snapshot(); len(events) != 0 {
		t.Fatalf("old work replayed on replacement: %v", events)
	}
	if used, err := (checkedClickPlan{x: 1, y: 2, button: "right"}).tryPortal(false); !used || err != nil {
		t.Fatalf("new device inherited the old hold: used=%t err=%v", used, err)
	}
	if events, _ := next.snapshot(); !slices.Equal(events, []string{"absolute:17:1:2", "absolute:17:1:2", "button:273:true", "button:273:false"}) {
		t.Fatalf("new device events=%v", events)
	}
}

func (s *failingPortalClick) PointerMotionAbsolute(ctx context.Context, id uint32, x, y float64) error {
	_ = s.fakeHighLevelPortalSession.PointerMotionAbsolute(ctx, id, x, y)
	return s.moveErr
}

func (s *failingPortalClick) PointerButton(ctx context.Context, b int32, down bool) error {
	_ = s.fakeHighLevelPortalSession.PointerButton(ctx, b, down)
	if down {
		return s.downErr
	}
	return s.upErr
}

func TestCheckedPortalClickPrerequisitesAndOwnership(t *testing.T) {
	moveDenied := errors.New("fixture: move denied")
	downFailed := errors.New("fixture: button reply lost")
	upFailed := errors.New("fixture: release failed")
	for _, tc := range []struct {
		name                    string
		preheld                 bool
		moveErr, downErr, upErr error
		want                    []string
	}{
		{"normal", false, nil, nil, nil, []string{"absolute:17:7:8", "absolute:17:7:8", "button:272:true", "button:272:false"}},
		{"held", true, nil, nil, nil, []string{"button:272:true"}},
		{"move-failed", false, moveDenied, nil, nil, []string{"absolute:17:7:8"}},
		{"lost-press-ack", false, nil, downFailed, nil, []string{"absolute:17:7:8", "absolute:17:7:8", "button:272:true", "button:272:false"}},
		{"release-failed", false, nil, downFailed, upFailed, []string{"absolute:17:7:8", "absolute:17:7:8", "button:272:true", "button:272:false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
			f.streams = []inputportal.Stream{{NodeID: 17, HasPosition: true, Size: inputportal.Size{Width: 64, Height: 64}, HasSize: true}}
			session := &failingPortalClick{f, tc.moveErr, tc.downErr, tc.upErr}
			remoteDesktopInputState.Lock()
			remoteDesktopInputState.session = session
			remoteDesktopInputState.Unlock()
			t.Cleanup(func() {
				remoteDesktopInputState.Lock()
				remoteDesktopInputState.session = f
				remoteDesktopInputState.Unlock()
			})
			if tc.preheld {
				_, err := withRemoteDesktopInput(inputportal.DevicePointer, func(s remoteDesktopInputSession) error {
					return s.PointerButton(t.Context(), 272, true)
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			// A failed release must stop even a requested double click
			// before its second target reassertion or press.
			p := checkedClickPlan{x: 7, y: 8, button: "left", double: tc.upErr != nil}
			used, err := p.tryPortal(false)
			if !used {
				t.Fatal("did not use the installed fixture")
			}
			for _, cause := range []error{tc.moveErr, tc.downErr, tc.upErr} {
				if cause != nil && !errors.Is(err, cause) {
					t.Fatalf("lost error %v: %v", cause, err)
				}
			}
			if errors.Is(err, ErrInputOwnership) != tc.preheld ||
				errors.Is(err, ErrInputReleasePending) != (tc.upErr != nil) || (err == nil) != (tc.name == "normal") {
				t.Fatalf("unexpected result: %v", err)
			}
			if tc.upErr != nil {
				if _, err := p.tryPortal(false); !errors.Is(err, ErrInputOwnership) {
					t.Fatalf("ambiguous release allowed a new click: %v", err)
				}
			}
			if events, _ := f.snapshot(); !slices.Equal(events, tc.want) {
				t.Fatalf("events=%v, want %v", events, tc.want)
			}
		})
	}
}
