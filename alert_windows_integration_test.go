//go:build windows && !cgo && windowsintegration

package robotgo

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

const (
	requireWindowsAlert = "ROBOTGO_REQUIRE_WINDOWS_ALERT_INTEGRATION"
	windowsAlertChild   = "ROBOTGO_WINDOWS_ALERT_FIXTURE"
	dialogMessage       = "RobotGo 私有 🪟 fixture"
)

func TestPureGoWindowsAlertRuntime(t *testing.T) {
	if os.Getenv(requireWindowsAlert) != "1" {
		t.Skip("requires the isolated hosted Windows dialog fixture")
	}
	for _, action := range []string{"Accept", "Cancel", "TitlebarClose", "CancelCleanup"} {
		t.Run(action, func(t *testing.T) { runWindowsAlertChild(t, action) })
	}
}

func runWindowsAlertChild(t *testing.T, action string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	nonce := rand.Text()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsAlertFixtureChild$", "-test.timeout=15s", "--", action, nonce)
	cmd.Env = append(os.Environ(), windowsAlertChild+"=1")
	cmd.Stderr = io.Discard
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	// EOF is an independent parent-liveness signal even if CI kills us before
	// deferred cancellation can run. The helper itself creates no children.
	parentLease, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parentLease.Close() }()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = cmd.Wait() // Reap after cancellation; a nonzero exit is expected.
		}
	}()
	var process windows.Handle
	var duplicateErr error
	if err := cmd.Process.WithHandle(func(h uintptr) {
		self := windows.CurrentProcess()
		duplicateErr = windows.DuplicateHandle(self, windows.Handle(h), self, &process, windows.SYNCHRONIZE, false, 0)
	}); err != nil || duplicateErr != nil {
		t.Fatalf("retain helper process identity: %v", errors.Join(err, duplicateErr))
	}
	defer func() {
		if err := windows.CloseHandle(process); err != nil {
			t.Error(err)
		}
	}()
	ready, received := false, false
	var closeLeaseErr error
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		switch scanner.Text() {
		case nonce + ":ready":
			ready = true
			if action == "CancelCleanup" {
				// Withdraw the owner's lease with the verified modal still open.
				// The deadline remains a backstop, not a cleanup receipt.
				closeLeaseErr = parentLease.Close()
			}
		case nonce + ":result":
			received = true
		}
	}
	waitErr := cmd.Wait()
	waited = true
	failureStage := "not-reported"
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		exitCode = exitErr.ExitCode()
		if stage, ok := windowsAlertFixtureStageForExitCode(exitCode); ok {
			failureStage = stage
		}
	}
	// Keep a waitable handle for the exact process (not a PID lookup after
	// exit). Win32 termination destroys every window owned by its threads.
	state, err := windows.WaitForSingleObject(process, 1000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("dialog helper remained alive: wait=%d, error=%v", state, err)
	}
	if err := scanner.Err(); err != nil || !ready {
		t.Fatalf("fixture did not verify its modal dialog: stage=%s read=%v, wait=%v, context=%v",
			failureStage, err, waitErr, ctx.Err())
	}
	if action == "CancelCleanup" {
		if closeLeaseErr != nil || ctx.Err() != nil || !windowsAlertHasLeaseReceipt(exitCode, received) {
			t.Fatalf("open dialog did not exit on lease loss: close=%v context=%v exit=%d result=%t",
				closeLeaseErr, ctx.Err(), exitCode, received)
		}
		return
	}
	if waitErr != nil || !received {
		t.Fatalf("self-owned dialog did not return the expected result: stage=%s wait=%v", failureStage, waitErr)
	}
}

func TestWindowsAlertFixtureChild(t *testing.T) {
	if os.Getenv(requireWindowsAlert) != "1" || os.Getenv(windowsAlertChild) != "1" {
		t.Skip("subprocess of Windows dialog fixture only")
	}
	args := os.Args
	if len(args) < 4 || args[len(args)-3] != "--" {
		t.Fatal("missing fixture arguments")
	}
	action, nonce := args[len(args)-2], args[len(args)-1]
	if len(nonce) < 26 || len(nonce) > 64 {
		t.Fatal("invalid dialog nonce")
	}
	switch action {
	case "Accept", "Cancel", "TitlebarClose", "CancelCleanup":
	default:
		t.Fatal("invalid fixture action")
	}
	go func() {
		var b [1]byte
		if n, err := os.Stdin.Read(b[:]); n == 0 && errors.Is(err, io.EOF) {
			os.Exit(windowsAlertLeaseLost)
		}
		os.Exit(14)
	}()
	var stage atomic.Uint32
	guard := time.AfterFunc(12*time.Second, func() {
		os.Exit(windowsAlertStageExitBase + int(stage.Load()))
	})
	defer guard.Stop()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pid, tid := uint32(os.Getpid()), windows.GetCurrentThreadId()
	title := "ロボット 🪟 " + nonce
	twoButtons := action != "Accept"
	matched, queued := false, false
	var timer uintptr
	// SetTimer delivers the callback inside MessageBoxW's own modal loop.
	// GetActiveWindow returns only the active window of the calling thread;
	// do not use GetForegroundWindow, global enumeration or OS input injection.
	callback := windows.NewCallback(func(h uintptr, _ uint32, id uintptr, _ uint32) uintptr {
		if matched || h != 0 || id != timer || windows.GetCurrentThreadId() != tid {
			return 0
		}
		dialog := win.GetActiveWindow()
		if dialog == 0 {
			return 0
		}
		stage.Store(uint32(windowsAlertStageActiveWindow))
		if !ownedDialogClass(dialog, tid, pid, "#32770") || !win.IsWindowVisible(dialog) ||
			!dialogTextMatches(dialog, title) {
			return 0
		}
		stage.Store(uint32(windowsAlertStageDialogIdentity))
		if !ownedDialogMessage(dialog, tid, pid) {
			return 0
		}
		stage.Store(uint32(windowsAlertStageDialogMessage))
		buttons, complete := ownedVisibleDialogButtons(dialog, tid, pid)
		ok, cancelButton, controlsMatch := selectWindowsAlertFixtureButtons(twoButtons, buttons,
			windowsAlertFixtureButton(win.GetDlgItem(dialog, alertIDOK)),
			windowsAlertFixtureButton(win.GetDlgItem(dialog, alertIDCancel)))
		if !complete || !controlsMatch {
			return 0
		}
		stage.Store(uint32(windowsAlertStageDialogControls))
		matched = true
		if _, err := fmt.Fprintln(os.Stdout, nonce+":ready"); err != nil {
			os.Exit(13)
		}
		switch action {
		case "Accept":
			queued = win.PostMessage(win.HWND(ok), win.BM_CLICK, 0, 0) != 0
		case "Cancel":
			queued = win.PostMessage(win.HWND(cancelButton), win.BM_CLICK, 0, 0) != 0
		case "TitlebarClose":
			queued = win.PostMessage(dialog, win.WM_SYSCOMMAND, win.SC_CLOSE, 0) != 0
		}
		if queued {
			stage.Store(uint32(windowsAlertStageActionQueued))
		}
		return 0
	})
	timer = win.SetTimer(0, 0, 40, callback)
	if timer == 0 {
		t.Fatal("cannot install fixture thread timer")
	}
	defer func() {
		if !win.KillTimer(0, timer) {
			t.Error("cannot dispose fixture thread timer")
		}
	}()
	cancelLabel := ""
	if twoButtons {
		cancelLabel = "取消"
	}
	accepted, err := AlertE(title, dialogMessage, "確認", cancelLabel)
	if err != nil || !matched || !queued || accepted != (action == "Accept") {
		t.Fatalf("unexpected owned dialog result: accepted=%t matched=%t queued=%t err=%v", accepted, matched, queued, err)
	}
	if _, err := fmt.Fprintln(os.Stdout, nonce+":result"); err != nil {
		t.Fatal(err)
	}
}

func ownedVisibleDialogButtons(dialog win.HWND, tid, pid uint32) ([]windowsAlertFixtureButton, bool) {
	buttons := make([]windowsAlertFixtureButton, 0, 2)
	child := win.GetWindow(dialog, win.GW_CHILD)
	for range 32 {
		if child == 0 {
			return buttons, true
		}
		if ownedDialogClass(child, tid, pid, "Button") && win.GetParent(child) == dialog && win.IsWindowVisible(child) {
			buttons = append(buttons, windowsAlertFixtureButton(child))
		}
		child = win.GetWindow(child, win.GW_HWNDNEXT)
	}
	if child != 0 {
		return nil, false
	}
	return buttons, true
}

func ownedDialogClass(hwnd win.HWND, tid, pid uint32, class string) bool {
	if hwnd == 0 {
		return false
	}
	var owner uint32
	thread, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
	if err != nil || thread != tid || owner != pid {
		return false
	}
	var buf [32]uint16
	n, err := windows.GetClassName(windows.HWND(hwnd), &buf[0], int32(len(buf)))
	return err == nil && strings.EqualFold(windows.UTF16ToString(buf[:n]), class)
}

func dialogTextMatches(hwnd win.HWND, expected string) bool {
	var buf [96]uint16
	n := win.GetWindowText(hwnd, &buf[0], int32(len(buf)))
	return n > 0 && n < int32(len(buf)-1) && windows.UTF16ToString(buf[:n]) == expected
}

func ownedDialogMessage(dialog win.HWND, tid, pid uint32) bool {
	child := win.GetWindow(dialog, win.GW_CHILD)
	for range 32 {
		if child == 0 {
			break
		}
		if ownedDialogClass(child, tid, pid, "Static") && win.GetParent(child) == dialog && dialogTextMatches(child, dialogMessage) {
			return true
		}
		child = win.GetWindow(child, win.GW_HWNDNEXT)
	}
	return false
}
