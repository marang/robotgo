//go:build !cgo

package robotgo

import (
	"errors"
	"slices"
	"testing"
)

func TestLegacyPointerIgnoresPendingReleaseOnDifferentDevice(t *testing.T) {
	s := checkedClickRecoveryDevice(t)()
	s.upErr = errors.New("fixture: uncertain release")
	if err := MoveClickE(3, 5); !errors.Is(err, ErrInputReleasePending) {
		t.Fatal(err)
	}
	t.Setenv(envWaylandDisplay, "")
	t.Setenv(envDisplay, "invalid-fixture-not-an-X11-address")
	native := &fakePureGoInputBackend{name: featureBackendPureGoX11}
	installFakePureGoInputBackend(t, native)
	if err := ClickImmediateE("left"); err != nil {
		t.Fatal(err)
	}
	DragSmooth(3, 5, 0.0, 0.0, 0)
	if want := []string{"click:left:false", "drag:3:5:0:0"}; !slices.Equal(native.calls, want) {
		t.Fatalf("native events = %v; want %v", native.calls, want)
	}
	before, _ := s.snapshot()
	s.upErr = nil
	if err := MouseUp("left"); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.snapshot(); !slices.Equal(after, append(before, "button:272:false")) {
		t.Fatalf("recovery did not stay on original portal device: %v -> %v", before, after)
	}
}
