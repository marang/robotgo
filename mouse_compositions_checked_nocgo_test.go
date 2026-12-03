//go:build !cgo

package robotgo

import (
	"errors"
	"testing"
)

func TestCheckedPureGoClickValidatesBeforeRefusing(t *testing.T) {
	b := &fakePureGoInputBackend{}
	installFakePureGoInputBackend(t, b)
	for _, f := range []func(int, int, ...interface{}) error{MoveClickE, MovesClickE} {
		if err := f(2, 3, 123); err == nil || errors.Is(err, ErrNotSupported) {
			t.Fatalf("invalid click options: %v", err)
		}
	}
	if len(b.calls) != 0 {
		t.Fatalf("invalid options reached backend: %v", b.calls)
	}
}
