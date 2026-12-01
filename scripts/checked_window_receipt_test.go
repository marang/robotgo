package scripts_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMacOSOwnedClickRequiresItsOwnReceipt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fake shell entrypoints run on the Linux source-contract worker")
	}
	dir := t.TempDir()
	fakeGo := `#!/bin/sh
if [ "$1" = env ]; then echo darwin; exit 0; fi
for child in '' /owned-window-lifecycle /owned-input /cancellation-reaps-fixture; do
  echo "--- PASS: TestDarwinWindowRuntime${child} (0.01s)"
done
if [ "$CGO_ENABLED" = 0 ]; then printf '%s\n' "$DISPOSABLE_PURE_RESULT"; fi
`
	for file, program := range map[string]string{"go": fakeGo, "xcrun": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(program), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const good = "    --- PASS: TestDarwinWindowRuntime/owned-input/checked-move-click (0.01s)"
	for _, tc := range []struct {
		name, pureResult string
		ok               bool
	}{
		{"pass", good, true},
		{"no-child-result", "", false},
		{"truncated", good[:len(good)-2], false},
		{"skip", strings.Replace(good, "PASS:", "SKIP:", 1), false},
		{"pass-and-fail", good + "\n" + strings.Replace(good, "PASS:", "FAIL:", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bash", "./run-macos-window-evidence.sh")
			cmd.Env = []string{
				"PATH=" + dir + ":/usr/bin:/bin",
				"RUNNER_ENVIRONMENT=github-hosted",
				"RUNNER_TEMP=" + dir,
				"DISPOSABLE_PURE_RESULT=" + tc.pureResult,
			}
			if _, err := cmd.CombinedOutput(); (err == nil) != tc.ok || ctx.Err() != nil {
				t.Fatalf("owned fixture receipt result=%v, context=%v, want success=%t", err, ctx.Err(), tc.ok)
			}
		})
	}
}
