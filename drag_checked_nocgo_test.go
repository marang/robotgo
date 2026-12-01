//go:build !cgo

package robotgo

import (
	"errors"
	"testing"
)

func TestCheckedDragValidatesBeforeRefusing(t *testing.T) {
	b := &fakePureGoInputBackend{}
	installFakePureGoInputBackend(t, b)
	zeroInputDelays(t)
	for _, args := range [][]string{{"wheelUp"}, {"right", "left"}} {
		if err := DragE(3, 4, args...); err == nil || errors.Is(err, ErrNotSupported) {
			t.Fatalf("invalid button %q: %v", args, err)
		}
	}
	if err := DragSmoothE(3, 4, "invalid"); err == nil || errors.Is(err, ErrNotSupported) || len(b.calls) != 0 {
		t.Fatalf("invalid options: %v %v", err, b.calls)
	}
}
