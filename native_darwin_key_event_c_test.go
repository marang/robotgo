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

func TestNativeDarwinKeyEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "go", "env", "CC").CombinedOutput()
	if err != nil {
		t.Fatalf("resolve C compiler: %v\n%s", err, output)
	}
	compiler, err := splitNativeScaleCompiler(strings.TrimSpace(string(output)))
	if err != nil || len(compiler) == 0 || compiler[0] == "" {
		t.Fatalf("invalid C compiler command %q: %v", output, err)
	}
	run := func(t *testing.T, options ...string) {
		t.Helper()
		binary := filepath.Join(t.TempDir(), "darwin-key-events")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		args := append(slices.Clone(compiler[1:]), "-std=c11", "-Wall", "-Werror", "-DNDEBUG",
			"testdata/native_darwin_key_event_harness.c", "-o", binary)
		args = append(args, options...)
		if out, err := exec.CommandContext(ctx, compiler[0], args...).CombinedOutput(); err != nil {
			t.Fatalf("compile create-only fixture: %v\n%s", err, out)
		}
		if out, err := exec.CommandContext(ctx, binary).CombinedOutput(); err != nil {
			t.Fatalf("run create-only fixture: %v\n%s", err, out)
		}
	}
	t.Run("mock", func(t *testing.T) { run(t) })
	if runtime.GOOS == "darwin" {
		t.Run("CoreGraphics", func(t *testing.T) {
			run(t, "-DROBOTGO_DARWIN_SDK", "-framework", "CoreGraphics", "-framework", "CoreFoundation")
		})
	}
}
