//go:build cgo

package robotgo

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCheckedSmoothCoordinateConversion(t *testing.T) {
	for _, scale := range []float64{0, -1, math.Inf(1), math.NaN(), math.SmallestNonzeroFloat64} {
		if _, _, err := checkedSmoothTarget(1, -1, scale, DisplayServerUnknown); err == nil {
			t.Fatalf("accepted invalid scaled target: %v", scale)
		}
	}
	if x, y, err := checkedSmoothTarget(-9, 7, 2, DisplayServerUnknown); err != nil || x != -4 || y != 3 {
		t.Fatalf("scaled target=(%d,%d), err=%v", x, y, err)
	}
	if _, _, err := checkedSmoothRelativeTarget(math.MaxInt32, 0, 1, 0, DisplayServerUnknown); err == nil {
		t.Fatal("relative target wrapped")
	}
}

func TestCheckedSmoothWaylandNeverUsesUnobservedOrigin(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Wayland policy")
	}
	t.Setenv("WAYLAND_DISPLAY", "robotgo-no-compositor")
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := MoveSmoothE(1, 2); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("absolute smooth: %v", err)
	}
	if err := MoveSmoothRelativeE(1, 2); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("missing native relative backend: %v", err)
	}
	if err := MoveSmoothRelativeE(math.MaxInt32, 1); err == nil || errors.Is(err, ErrNotSupported) {
		t.Fatalf("oversized delta was not rejected before any protocol probe: %v", err)
	}
}

func TestNativeSmoothPathProgressAndFailure(t *testing.T) {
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
	bin := filepath.Join(t.TempDir(), "smooth-path")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	// This fixture links only the interpolation kernel, never a window system.
	args := append(cmd[1:], "-std=gnu11", "testdata/native_smooth_path.c", "-lm", "-o", bin)
	if out, err := exec.CommandContext(ctx, cmd[0], args...).CombinedOutput(); err != nil {
		t.Fatalf("compile: %s: %v", out, err)
	}
	if out, err := exec.CommandContext(ctx, bin).CombinedOutput(); err != nil {
		t.Fatalf("run: %s: %v", out, err)
	}
}
