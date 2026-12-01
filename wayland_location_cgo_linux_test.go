//go:build cgo

package robotgo

import "testing"

func TestHyprlandLocationDoesNotRebaseLegacyRelativeInput(t *testing.T) {
	fixedCursorFixture(t, -310, 47)
	const dx, dy = 2, -3
	if x, y := MoveArgs(dx, dy); x != -310+dx || y != 47+dy {
		t.Fatalf("explicit relative coordinates = (%d,%d)", x, y)
	}
	// Check arguments to ScrollRelative and MoveSmoothRelative without
	// submitting a scroll or mouse event.
	calls := 0
	withLegacyRelativeInputArgs(dx, dy, func(x, y int) {
		calls++
		if x != dx || y != dy {
			t.Fatalf("relative input arguments = (%d,%d), want (%d,%d)", x, y, dx, dy)
		}
	})
	if calls != 1 {
		t.Fatalf("relative input dispatches = %d, want 1", calls)
	}
}

func TestHyprlandLocationMixedSessionDoesNotDispatchRelativeInput(t *testing.T) {
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envDisplay, ":77")
	for _, marker := range []struct{ name, env, value string }{
		{"session-type", cursorSessionTypeEnv, string(DisplayServerWayland)},
		{"inherited-fd", cursorInheritedSocketEnv, "7"},
		{"empty-inherited-fd", cursorInheritedSocketEnv, ""},
	} {
		t.Run(marker.name, func(t *testing.T) {
			t.Setenv(cursorSessionTypeEnv, "")
			unsetInheritedCursorSocket(t)
			t.Setenv(marker.env, marker.value)
			if !waylandLocationSelected() || selectedDisplayServer() != DisplayServerX11 {
				t.Fatal("fixture did not select conflicting observation and input backends")
			}
			withLegacyRelativeInputArgs(2, 3, func(x, y int) {
				t.Fatalf("unexpected relative input dispatch (%d,%d)", x, y)
			})
		})
	}
}
