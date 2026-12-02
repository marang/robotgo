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
	darwinAlertBundleEnv = "ROBOTGO_TEST_OWNED_ALERT_BUNDLE_ID"
	darwinAlertStageFD   = 3 // only ExtraFiles entry, write-only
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
	var entered atomic.Bool
	// AppKit owns every window in this one-purpose process. Close its windows
	// even if the test parent dies, or our main thread never leaves runModal.
	go func() {
		var b [1]byte
		if n, err := os.Stdin.Read(b[:]); n == 0 && errors.Is(err, io.EOF) {
			if selection == "CancelCleanup" && !entered.Load() {
				os.Exit(38)
			}
			os.Exit(darwinAlertLeaseLost)
		}
		os.Exit(36)
	}()
	watchdog := time.AfterFunc(15*time.Second, func() {
		product := 0
		if entered.Load() {
			product = 1 + int(darwinalert.FixtureAppKitStage())
		}
		os.Exit(darwinWatchdogBase + product)
	})
	defer watchdog.Stop()
	darwinalert.RequireAppKitForFixture()
	handle, err := purego.Dlopen(library, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 24
	}
	// Keep the fixture library loaded until process exit: AppKit can retain
	// Swift objects and callbacks for the lifetime of its NSApplication.
	var run func(string, int32, uintptr, int32) int32
	purego.RegisterLibFunc(&run, handle, "robotgo_test_owned_alert")
	show := purego.NewCallback(func() int32 {
		entered.Store(true)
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
	if result := run(token, action, show, darwinAlertStageFD); result != 0 {
		return int(result)
	}
	if !entered.Load() {
		return 38
	}
	fmt.Print(darwinAlertReceipt)
	return 0
}

func TestPureGoDarwinAlertIntegration(t *testing.T) {
	if os.Getenv(darwinAlertGate) != "1" {
		t.Skip("requires an explicitly isolated macOS GUI runner")
	}
	dir := t.TempDir()
	library := filepath.Join(dir, "owned-alert.dylib")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	control, controlID := makeDarwinAlertBundle(t, dir, "control")
	product, productID := makeDarwinAlertBundle(t, dir, "product")
	// Copy the actual executable bytes; a symlink can resolve to the original
	// unbundled go test executable and defeat the launch comparison.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.OpenFile(product, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, input)
	if err := errors.Join(copyErr, output.Close()); err != nil {
		t.Fatal(err)
	}
	buildSwift := func(output string, flags ...string) {
		t.Helper()
		args := append([]string{"swiftc", "-parse-as-library", "-module-cache-path", filepath.Join(dir, "modules")}, flags...)
		build := exec.CommandContext(ctx, "/usr/bin/xcrun", append(args, "-o", output, "testdata/darwin_alert_fixture.swift")...)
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
	}
	buildSwift(control, "-D", "ROBOTGO_STANDALONE_ALERT")
	buildSwift(library, "-emit-library")
	for _, selection := range []string{darwinAlertControl, "Accept", "Reject", "CancelCleanup", "Abort"} {
		t.Run(selection, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var nonce [8]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				t.Fatal(err)
			}
			token := hex.EncodeToString(nonce[:])
			id := productID
			child := exec.CommandContext(ctx, product, darwinAlertChild, library, selection, token)
			if selection == darwinAlertControl {
				id = controlID
				child = exec.CommandContext(ctx, control, "--robotgo-standalone-alert-control", token)
			}
			child.Env = append(os.Environ(), darwinAlertBundleEnv+"="+id)
			child.WaitDelay = 2 * time.Second
			stages, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stages.Close()
			defer writer.Close()
			child.ExtraFiles = []*os.File{writer}
			owner, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = owner.Close() }()
			stdout, err := child.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			_ = writer.Close()
			// A byte limit bounds storage, not time if something inherited a
			// writer. Make both reads obey the same case deadline as the wait.
			stop := context.AfterFunc(ctx, func() {
				_ = stdout.Close()
				_ = stages.Close()
			})
			defer stop()
			var out []byte
			var readErr error
			if selection == "CancelCleanup" {
				// Wait for the advertised live public modal before withdrawing
				// the lease; a bad/short receipt still cleans up but never passes.
				out = make([]byte, len(darwinAlertReady))
				_, readErr = io.ReadFull(stdout, out)
				closeErr := owner.Close()
				extra, err := io.ReadAll(io.LimitReader(stdout, 1))
				out = append(out, extra...)
				readErr = errors.Join(readErr, closeErr, err)
			} else {
				out, readErr = io.ReadAll(io.LimitReader(stdout, int64(len(darwinControlReceipt)+1)))
			}
			waitErr := child.Wait() // direct child, including timeout/cancellation
			code := child.ProcessState.ExitCode()
			var exitErr *exec.ExitError
			validWait := waitErr == nil
			if selection == "CancelCleanup" {
				validWait = errors.As(waitErr, &exitErr) && exitErr.ExitCode() == darwinAlertLeaseLost
			}
			raw, stageErr := io.ReadAll(io.LimitReader(stages, darwinAlertMaxProgress+1))
			progress, err := parseDarwinAlertProgress(raw, selection == darwinAlertControl)
			if !validWait || ctx.Err() != nil || readErr != nil || stageErr != nil || err != nil ||
				!darwinAlertQualified(selection, string(out), code, progress) {
				t.Fatalf("owned %s did not verify action/result/cleanup: %s; %s; receipt I/O=%v, progress I/O=%v (%v)",
					selection, darwinAlertExitReason(code, waitErr), progress, readErr, stageErr, err)
			}
		})
	}
}

func makeDarwinAlertBundle(t *testing.T, dir, role string) (binary, id string) {
	t.Helper()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id = "com.izoone.robotgo.alertfixture." + role + "-" + hex.EncodeToString(nonce[:])
	contents := filepath.Join(dir, role+".app", "Contents")
	executables := filepath.Join(contents, "MacOS")
	if err := os.MkdirAll(executables, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "RobotGoAlertFixture"
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>%s</string>
<key>CFBundleIdentifier</key><string>%s</string>
<key>CFBundleName</key><string>%s</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>NSPrincipalClass</key><string>RobotGoOwnedAlertApplication</string>
<key>LSUIElement</key><true/>
</dict></plist>`, name, id, name)
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(executables, name), id
}
