//go:build cgo

package robotgo

import (
	"context"
	"go/build"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCheckedNativeButtonBackendSelection(t *testing.T) {
	// Match the production build constraints without consulting a display or
	// invoking a gesture. A desktop build must select only the refusal stubs.
	for _, platform := range []string{"darwin", "windows", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			platformBuild := build.Default
			platformBuild.GOOS, platformBuild.GOARCH, platformBuild.CgoEnabled = platform, arch, true
			for file, want := range map[string]bool{
				"mouse_button_composites_unsupported_cgo.go": platform != "linux",
				"drag_checked_linux_cgo.go":                  platform == "linux",
				"mouse_click_checked_cgo.go":                 platform == "linux",
			} {
				got, err := platformBuild.MatchFile(".", file)
				if err != nil || got != want {
					t.Errorf("%s/%s: %s selected=%t, want %t; err=%v", platform, arch, file, got, want, err)
				}
			}
		}
	}
}

func TestNativeSharedDesktopButtonTransitionsUnsupported(t *testing.T) {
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
