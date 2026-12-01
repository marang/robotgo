package darwininput

import (
	"errors"
	"slices"
	"testing"
)

type mediaTransition struct {
	code uint16
	down bool
}

var mediaTestKeys = map[string]uint16{
	"audio_vol_up": 0, "audio_vol_down": 1, "lights_mon_up": 2, "lights_mon_down": 3,
	"audio_mute": 7, "audio_play": 16, "audio_pause": 16, "audio_next": 17, "audio_prev": 18,
	"lights_kbd_up": 21, "lights_kbd_down": 22, "lights_kbd_toggle": 23,
}

var errFakeMedia = errors.New("synthetic media failure")

type fakeMediaTransport struct {
	createCount, postCount int
	failCreate             int
	failPosts              []int
	live                   map[uintptr]mediaTransition
	submitted              []mediaTransition
}

func (f *fakeMediaTransport) createMediaEvent(code uint16, down bool) (uintptr, error) {
	f.createCount++
	if f.createCount == f.failCreate {
		return 0, errFakeMedia
	}
	if f.live == nil {
		f.live = make(map[uintptr]mediaTransition)
	}
	event := uintptr(f.createCount)
	f.live[event] = mediaTransition{code, down}
	return event, nil
}

func (f *fakeMediaTransport) postMediaEvent(event uintptr) error {
	t, ok := f.live[event]
	if !ok {
		panic("posted non-owned test event")
	}
	f.postCount++
	if slices.Contains(f.failPosts, f.postCount) {
		return errFakeMedia
	}
	f.submitted = append(f.submitted, t)
	return nil
}

func (f *fakeMediaTransport) releaseMediaEvent(event uintptr) {
	if _, ok := f.live[event]; !ok {
		panic("double release of test event")
	}
	delete(f.live, event)
}

func TestMediaKeyTapMappings(t *testing.T) {
	for name, code := range mediaTestKeys {
		t.Run(name, func(t *testing.T) {
			s := &fakeInputSystem{keyStateErr: errors.New("NX codes are not physical keycodes")}
			b := testBackend(s, nil)
			if err := b.Key(KeyEvent{Key: name, Tap: true}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(s.submitted, []mediaTransition{{code, true}, {code, false}}) ||
				len(s.live) != 0 || len(b.ownedMedia) != 0 || len(s.keyEvents) != 0 {
				t.Fatalf("submitted %v; live=%d, held=%d, ordinary events=%d", s.submitted, len(s.live), len(b.ownedMedia), len(s.keyEvents))
			}
		})
	}
}

func TestMediaKeyOwnershipAndSourceIsolation(t *testing.T) {
	s := &fakeInputSystem{}
	b := testBackend(s, nil)
	for _, key := range []string{"a", "audio_vol_up", "audio_play"} {
		if err := b.Key(KeyEvent{Key: key, Down: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []KeyEvent{{Key: "audio_pause", Tap: true}, {Key: "audio_play", Down: true}, {Key: "audio_mute"}} {
		if err := b.Key(e); !errors.Is(err, ErrOwnership) {
			t.Fatalf("%+v: %v", e, err)
		}
	}
	if err := b.Key(KeyEvent{Key: "AUDIO_PAUSE"}); err != nil {
		t.Fatal(err)
	}
	if len(s.keyEvents) != 1 || !s.keys[keyA] || len(b.ownedKeys) != 1 || len(s.live) != 1 {
		t.Fatal("media alias release changed physical A or volume ownership")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.submitted, []mediaTransition{{0, true}, {16, true}, {16, false}, {0, false}}) ||
		s.keys[keyA] || len(s.live) != 0 || s.closeCalls != 1 {
		t.Fatalf("incorrect teardown: %#v", s)
	}
}

func TestMediaKeyRejectionsDoNotSubmit(t *testing.T) {
	for _, e := range []KeyEvent{{Key: "audio_play", Tap: true, PID: 1},
		{Key: "audio_mute", Down: true, Modifiers: []string{"ctrl"}}, {Key: "audio_next", PID: 7},
		{Key: "audio_stop"}, {Key: "audio_random"}, {Key: "audio_repeat"}, {Key: "audio_rewind"}, {Key: "audio_forward"}} {
		b := newBackend(func() (inputSystem, error) {
			t.Fatal("opened native system for unsupported media request")
			return nil, nil
		}, nil)
		if err := b.Key(e); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%+v: %v", e, err)
		}
	}
	for _, test := range []struct {
		system *fakeInputSystem
		want   error
	}{{&fakeInputSystem{readyErr: ErrPermission}, ErrPermission},
		{&fakeInputSystem{modifierFlags: eventFlagMaskShift}, ErrOwnership},
		{&fakeInputSystem{modifierFlagsErr: errFakeMedia}, errFakeMedia}} {
		b := testBackend(test.system, nil)
		if err := b.Key(KeyEvent{Key: "audio_play", Down: true}); !errors.Is(err, test.want) || test.system.createCount != 0 {
			t.Fatalf("rejection: %v; created %d events", err, test.system.createCount)
		}
	}
}

func TestMediaOwnedUpCanRetryAfterPermissionLoss(t *testing.T) {
	s := &fakeInputSystem{}
	b := testBackend(s, nil)
	if err := b.Key(KeyEvent{Key: "audio_prev", Down: true}); err != nil {
		t.Fatal(err)
	}
	s.readyErr = ErrPermission
	if err := b.Key(KeyEvent{Key: "audio_prev"}); !errors.Is(err, ErrPermission) || len(s.live) != 1 {
		t.Fatalf("permission loss dropped the prepared release: %v", err)
	}
	s.readyErr = nil
	s.modifierFlags = eventFlagMaskShift // A later physical hold must not strand our release.
	if err := b.Key(KeyEvent{Key: "audio_prev", PID: 7}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("PID-targeted release was redirected: %v", err)
	}
	if err := b.Key(KeyEvent{Key: "audio_prev"}); err != nil || len(s.live) != 0 ||
		!slices.Equal(s.submitted, []mediaTransition{{18, true}, {18, false}}) {
		t.Fatalf("retry: %v, submissions %v, live %v", err, s.submitted, s.live)
	}
}

func TestMediaKeyPairFailures(t *testing.T) {
	for _, test := range []struct {
		name       string
		failCreate int
		failPosts  []int
		want       []mediaTransition
		held       int
	}{
		{"no down", 1, nil, nil, 0},
		{"no up", 2, nil, nil, 0},
		{"down not submitted", 0, []int{1}, nil, 0},
		{"up retried", 0, []int{2}, []mediaTransition{{16, true}, {16, false}}, 0},
		{"up retained", 0, []int{2, 3}, []mediaTransition{{16, true}}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &fakeInputSystem{fakeMediaTransport: fakeMediaTransport{failCreate: test.failCreate, failPosts: test.failPosts}}
			b := testBackend(s, nil)
			if err := b.Key(KeyEvent{Key: "audio_play", Tap: true}); !errors.Is(err, errFakeMedia) {
				t.Fatalf("tap failure: %v", err)
			}
			if !slices.Equal(s.submitted, test.want) || len(b.ownedMedia) != test.held || len(s.live) != test.held {
				t.Fatalf("submitted %v, holds %d, live %d", s.submitted, len(b.ownedMedia), len(s.live))
			}
			if test.held != 0 {
				s.failPosts = append(s.failPosts, s.postCount+1)
				if err := b.Close(); !errors.Is(err, errFakeMedia) || s.closeCalls != 0 || len(s.live) != 1 {
					t.Fatalf("failed cleanup abandoned owned event/source: %v", err)
				}
			}
			if err := b.Close(); err != nil || len(s.live) != 0 || s.closeCalls != 1 {
				t.Fatalf("final cleanup: %v, live %v, closed %d", err, s.live, s.closeCalls)
			}
		})
	}
}
