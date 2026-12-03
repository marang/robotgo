//go:build cgo

package robotgo

import (
	"errors"
	"reflect"
	"testing"
)

func TestCheckedDragRollsBackOnlyItsOwnHold(t *testing.T) {
	previous := mouseHolds
	mouseHolds = make(map[string]mouseHold)
	t.Cleanup(func() { mouseHolds = previous })
	moveErr, upErr := errors.New("motion interrupted"), errors.New("release pending")
	var calls []string
	toggle := func(server DisplayServer, button string, down bool) error {
		if server != DisplayServerWayland || button != "right" {
			t.Fatalf("lost affinity: %v %v", server, button)
		}
		if down {
			calls = append(calls, "down")
			return nil
		}
		calls = append(calls, "up")
		return upErr
	}
	move := func() error { calls = append(calls, "move"); return moveErr }
	err := runCheckedDragLocked("right", DisplayServerWayland, toggle, move)
	for _, want := range []error{moveErr, upErr, ErrInputReleasePending} {
		if !errors.Is(err, want) {
			t.Fatalf("lost error %v: %v", want, err)
		}
	}
	if !reflect.DeepEqual(calls, []string{"down", "move", "up"}) {
		t.Fatal(calls)
	}
	calls = nil
	if err := runCheckedDragLocked("right", DisplayServerX11, toggle, move); !errors.Is(err, ErrInputOwnership) || len(calls) != 0 {
		t.Fatalf("changed retained hold: %v %v", calls, err)
	}
	upErr = nil
	if err := releaseCheckedDragLocked("right", mouseHolds["right"], toggle); err != nil || len(mouseHolds) != 0 {
		t.Fatalf("retry: %v, holds=%v", err, mouseHolds)
	}
	calls = nil
	if err := runCheckedDragLocked("right", DisplayServerWayland, func(DisplayServer, string, bool) error { calls = append(calls, "refused"); return ErrInputOwnership }, move); !errors.Is(err, ErrInputOwnership) || !reflect.DeepEqual(calls, []string{"refused"}) {
		t.Fatalf("foreign press: %v %v", calls, err)
	}
	calls = nil
	err = runCheckedDragLocked("right", DisplayServerWayland, func(_ DisplayServer, _ string, down bool) error {
		if down {
			calls = append(calls, "queued")
			return errDragPressQueued
		}
		calls = append(calls, "flushed")
		return nil
	}, move)
	if !errors.Is(err, errDragPressQueued) || !reflect.DeepEqual(calls, []string{"queued", "flushed"}) || len(mouseHolds) != 0 {
		t.Fatalf("queued acquisition not unwound: %v %v %v", err, calls, mouseHolds)
	}
}

func TestCheckedWaylandCloseRetainsOnlyRetryableNativeOwnership(t *testing.T) {
	previous := mouseHolds
	mouseHolds = map[string]mouseHold{
		"left":   {backend: persistentInputBackendNative, server: DisplayServerWayland},
		"center": {backend: persistentInputBackendNative, server: DisplayServerWayland},
		"right":  {backend: persistentInputBackendNative, server: DisplayServerX11},
	}
	t.Cleanup(func() { mouseHolds = previous })
	releaseErr := errors.New("first pointer release failed")
	tried := map[string]int{}
	closed := 0
	release := func(server DisplayServer, name string, down bool) error {
		if server != DisplayServerWayland || down || name == "right" {
			t.Fatalf("foreign release: %v/%s", server, name)
		}
		tried[name]++
		if name == "left" && tried[name] == 1 {
			return releaseErr
		}
		return nil
	}
	closePointer := func() { closed++ }
	if err := closeOwnedWaylandPointerLocked(release, closePointer); !errors.Is(err, releaseErr) || !errors.Is(err, ErrInputReleasePending) {
		t.Fatal(err)
	}
	if len(mouseHolds) != 2 || !mouseHolds["left"].checkedDrag || closed != 0 || tried["center"] != 1 {
		t.Fatalf("failed teardown: %v %v closed=%d", mouseHolds, tried, closed)
	}
	if err := closeOwnedWaylandPointerLocked(release, closePointer); err != nil || len(mouseHolds) != 1 || closed != 1 || tried["left"] != 2 {
		t.Fatalf("retry: %v %v closed=%d", err, mouseHolds, closed)
	}
}
