//go:build !cgo

package robotgo

import (
	"errors"
	"reflect"
	"testing"
)

func TestCheckedDragBackendAndValidation(t *testing.T) {
	b := &fakePureGoInputBackend{}
	installFakePureGoInputBackend(t, b)
	zeroInputDelays(t)
	for _, args := range [][]string{{"wheelUp"}, {"right", "left"}} {
		if err := DragE(3, 4, args...); err == nil {
			t.Fatal("accepted", args)
		}
	}
	if err := DragSmoothE(3, 4, "invalid"); err == nil || len(b.calls) != 0 {
		t.Fatalf("invalid options: %v %v", err, b.calls)
	}
	if err := DragE(3, 4, "middle"); err != nil {
		t.Fatal(err)
	}
	b.operationErr = ErrPermissionDenied
	if err := DragSmoothE(5, 6, 0.0, 0.0, 0); !errors.Is(err, ErrPermissionDenied) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.calls, []string{"owned-drag:3:4:center", "drag:5:6:0:0"}) {
		t.Fatal(b.calls)
	}
}
