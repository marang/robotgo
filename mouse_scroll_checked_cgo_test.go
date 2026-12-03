//go:build cgo

package robotgo

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCheckedNativeScrollStatuses(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cc, err := exec.CommandContext(ctx, "go", "env", "CC").Output()
	if err != nil {
		t.Fatal(err)
	}
	compiler, err := splitNativeScaleCompiler(strings.TrimSpace(string(cc)))
	if err != nil || len(compiler) == 0 {
		t.Fatalf("invalid compiler %q: %v", cc, err)
	}
	for _, platform := range []string{"WINDOWS", "MACOSX", "LINUX", "X11"} {
		t.Run(platform, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "checked-scroll")
			if runtime.GOOS == "windows" {
				bin += ".exe"
			}
			args := append(slices.Clone(compiler[1:]), "-std=c11", "-Wall", "-Wextra", "-Werror", "-DIS_"+platform)
			if platform == "X11" {
				args = append(args, "-DIS_LINUX")
			}
			args = append(args, "testdata/native_checked_scroll.c", "-o", bin)
			if out, err := exec.CommandContext(ctx, compiler[0], args...).CombinedOutput(); err != nil {
				t.Fatalf("compile: %v\n%s", err, out)
			}
			if out, err := exec.CommandContext(ctx, bin).CombinedOutput(); err != nil {
				t.Fatalf("run: %v\n%s", err, out)
			}
		})
	}
}
