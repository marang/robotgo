//go:build darwin && !ios && !cgo && darwinintegration

package robotgo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"go.izoone.com/robotgo/internal/darwinalert"
)

const (
	darwinAlertGate      = "ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION"
	darwinAlertChild     = "--robotgo-owned-alert-helper"
	darwinAlertReceipt   = "owned alert dismissed\n"
	darwinAlertReady     = "owned alert ready; no click\n"
	darwinAlertLeaseLost = 22
)

func isDarwinAlertChild() bool {
	return os.Getenv(darwinAlertGate) == "1" && len(os.Args) == 5 && os.Args[1] == darwinAlertChild
}

func init() {
	// AppKit's main thread is the process's startup thread, not a goroutine
	// launched by testing. Only the isolated child needs to pin this thread.
	if isDarwinAlertChild() {
		runtime.LockOSThread()
	}
}

func TestMain(m *testing.M) {
	if isDarwinAlertChild() {
		os.Exit(runDarwinAlertChild(os.Args[2], os.Args[3], os.Args[4]))
	}
	os.Exit(m.Run())
}

func runDarwinAlertChild(library, selection, token string) int {
	if _, err := hex.DecodeString(token); err != nil || len(token) != 16 ||
		!filepath.IsAbs(library) {
		return 21
	}
	var action int32
	switch selection {
	case "Accept":
	case "Reject":
		action = 1
	case "CancelCleanup":
		action = 2
	case "Abort":
		action = 3
	default:
		return 21
	}
	// AppKit owns every window in this one-purpose process. Close its windows
	// even if the test parent dies, or our main thread never leaves runModal.
	go func() {
		var b [1]byte
		if n, err := os.Stdin.Read(b[:]); n == 0 && errors.Is(err, io.EOF) {
			os.Exit(darwinAlertLeaseLost)
		}
		os.Exit(36)
	}()
	// The watchdog can distinguish an unstarted application, a modal loop
	// that never ran, and a mismatch in our own alert. No AppKit object,
	// window text, log, or desktop state crosses the process boundary.
	var progress atomic.Int32
	time.AfterFunc(15*time.Second, func() { os.Exit(60 + int(progress.Load())) })
	darwinalert.RequireAppKitForFixture()
	handle, err := purego.Dlopen(library, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 24
	}
	// Keep the fixture library loaded until process exit: AppKit can retain
	// Swift objects and callbacks for the lifetime of its NSApplication.
	var run func(string, int32, uintptr, uintptr) int32
	purego.RegisterLibFunc(&run, handle, "robotgo_test_owned_alert")
	report := purego.NewCallback(func(stage int32) {
		if stage > 0 && int(stage) < len(darwinAlertStages) {
			progress.Store(stage)
		}
	})
	show := purego.NewCallback(func() int32 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		accepted, err := AlertE("Alert "+token, "Message "+token, "Accept "+token, "Reject "+token)
		if errors.Is(err, darwinalert.ErrFixtureFallback) {
			os.Exit(35)
		}
		if err != nil {
			return -1
		}
		if accepted {
			return 1
		}
		return 0
	})
	if result := run(token, action, show, report); result != 0 {
		return int(result)
	}
	fmt.Print(darwinAlertReceipt)
	return 0
}

var darwinAlertStages = [...]string{
	"loading the fixture", "starting AppKit", "entering the application run loop",
	"calling AlertE", "waiting for its modal window", "waiting for its visible content",
	"checking the expected message and buttons", "checking the buttons belong to this window",
	"waiting for the verified action", "stopping the completed fixture",
}

func darwinAlertFailure(err error) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if exitErr.ExitCode() == 35 {
			return "AppKit unavailable; system notification refused"
		}
		if stage := exitErr.ExitCode() - 60; stage >= 0 && stage < len(darwinAlertStages) {
			return "watchdog: " + darwinAlertStages[stage]
		}
	}
	return fmt.Sprint(err)
}

func TestPureGoDarwinAlertIntegration(t *testing.T) {
	if os.Getenv(darwinAlertGate) != "1" {
		t.Skip("requires an explicitly isolated macOS GUI runner")
	}
	dir := t.TempDir()
	library := filepath.Join(dir, "owned-alert.dylib")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "/usr/bin/xcrun", "swiftc", "-emit-library", "-module-cache-path",
		filepath.Join(dir, "modules"), "-o", library, "testdata/darwin_alert_fixture.swift")
	// A canceled Swift driver must not leave its frontend writing into TempDir.
	build.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	build.Cancel = func() error {
		err := syscall.Kill(-build.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	build.WaitDelay = 2 * time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build owned AppKit fixture: %v\n%s", err, out)
	}
	for _, selection := range []string{"Accept", "Reject", "CancelCleanup", "Abort"} {
		t.Run(selection, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var nonce [8]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(ctx, os.Args[0], darwinAlertChild, library, selection, hex.EncodeToString(nonce[:]))
			child.WaitDelay = 2 * time.Second
			owner, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = owner.Close() }()
			if selection == "CancelCleanup" {
				verifyDarwinAlertLeaseCleanup(t, child, owner)
				return
			}
			out, err := child.Output() // waits/reaps, also on cancellation
			if err != nil || string(out) != darwinAlertReceipt {
				t.Fatalf("owned %s fixture did not verify the action, response and closed window: %s", selection, darwinAlertFailure(err))
			}
		})
	}
}

// Do not inspect the desktop to find a vanished window. Its known AppKit
// owner must first acknowledge the exact live panel and then exit on loss of
// the lease, not on a button click, the independent watchdog or a signal.
func verifyDarwinAlertLeaseCleanup(t *testing.T, child *exec.Cmd, lease io.Closer) {
	t.Helper()
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	receipt := make([]byte, len(darwinAlertReady))
	_, readErr := io.ReadFull(stdout, receipt)
	closeErr := lease.Close()
	waitErr := child.Wait() // always reap, including a bad receipt or broken pipe
	var exitErr *exec.ExitError
	if readErr != nil || string(receipt) != darwinAlertReady || closeErr != nil ||
		!errors.As(waitErr, &exitErr) || exitErr.ExitCode() != darwinAlertLeaseLost {
		t.Fatalf("owned modal was not verified and reaped on lease loss: read=%v close=%v wait=%s", readErr, closeErr, darwinAlertFailure(waitErr))
	}
}
