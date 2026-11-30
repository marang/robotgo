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
	if x, y := legacyRelativeInputArgs(dx, dy); x != dx || y != dy {
		t.Fatalf("relative input arguments = (%d,%d), want (%d,%d)", x, y, dx, dy)
	}
}
