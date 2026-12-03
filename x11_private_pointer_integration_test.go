//go:build linux && x11integration && !wayland

package robotgo_test

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Each run owns a new server, its windows and both sides of every button
// transition. No inherited display, runtime socket or session is used.
func privatePointerServer(t *testing.T, run func(*x11InputHarness)) {
	t.Helper()
	if os.Getenv(x11RequiredEnv) != "1" {
		t.Skip("requires disposable Xvfb integration runner")
	}
	const marker = "owned-x11-pointer-check"
	if slices.Equal(flag.Args(), []string{marker}) {
		run(newX11InputHarness(t))
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xvfb-run", "-a", "-s", "-screen 0 1280x720x24 -screen 1 800x600x24 -nolisten tcp -noreset",
		os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=12s", "-test.v", "--", marker)
	dir := t.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TMPDIR=" + dir, "LANG=C", x11RequiredEnv + "=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" (") {
		t.Fatalf("private Xvfb: %v\n%s", err, out)
	}
}
