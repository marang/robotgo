//go:build cgo

package robotgo

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNativePhysicalButtonObservation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cc, err := exec.CommandContext(ctx, "go", "env", "CC").Output()
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := splitNativeScaleCompiler(strings.TrimSpace(string(cc)))
	if err != nil || len(cmd) == 0 {
		t.Fatalf("invalid compiler %q: %v", cc, err)
	}
	for _, platform := range []string{"WINDOWS", "MACOSX"} {
		t.Run(platform, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "button")
			if runtime.GOOS == "windows" {
				bin += ".exe"
			}
			args := append(slices.Clone(cmd[1:]), "-std=c11", "-Wall", "-Wextra", "-Werror", "-DIS_"+platform, "testdata/native_checked_desktop_button.c", "-o", bin)
			if out, err := exec.CommandContext(ctx, cmd[0], args...).CombinedOutput(); err != nil {
				t.Fatalf("compile: %v\n%s", err, out)
			}
			if out, err := exec.CommandContext(ctx, bin).CombinedOutput(); err != nil {
				t.Fatalf("run: %v\n%s", err, out)
			}
		})
	}
}

func TestNativeClickPlansRejectPhysicalHoldBeforeMotion(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		p, err := planCheckedMoveClick(1, 2, []interface{}{"right"}, smooth, 0)
		if err != nil {
			t.Fatal(err)
		}
		preheld := true
		probe := func() error {
			if preheld {
				return ErrInputOwnership
			}
			return nil
		}
		move := func() error { t.Fatal("moved the already-held pointer"); return nil }
		click := func() error { t.Fatal("pulsed the already-held button"); return nil }
		if err := p.runNative(probe, move, click); !errors.Is(err, ErrInputOwnership) {
			t.Fatal(err)
		}
	}
}

func TestCheckedScrollOriginDoesNotWrapOrSubstituteZero(t *testing.T) {
	for _, tc := range []struct {
		origin, delta int
		scale         float64
		want          int
		ok            bool
	}{
		{-7, 5, 1.5, -5, true}, // Truncate the scaled origin before adding.
		{0, 10, 0, 0, false},
		{0, 10, math.NaN(), 0, false},
		{0, 10, math.Inf(1), 0, false},
		{math.MaxInt32, 1, 1, 0, false},
		{math.MinInt32, 0, 1, 0, false},
		{math.MinInt32, 1, 1, -math.MaxInt32, true},
	} {
		got, ok := checkedScrollOrigin(tc.origin, tc.delta, tc.scale)
		if got != tc.want || ok != tc.ok {
			t.Errorf("origin %d, delta %d, scale %v: got (%d,%v), want (%d,%v)", tc.origin, tc.delta, tc.scale, got, ok, tc.want, tc.ok)
		}
	}
}
