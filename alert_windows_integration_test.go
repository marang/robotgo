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
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		switch scanner.Text() {
		case nonce + ":ready":
			ready = true
			if action == "CancelCleanup" {
				// Cancel with the verified modal dialog still open.
				cancel()
			}
		case nonce + ":result":
			received = true
		}
	}
	waitErr := cmd.Wait()
	waited = true
	// Keep a waitable handle for the exact process (not a PID lookup after
	// exit). Win32 termination destroys every window owned by its threads.
	state, err := windows.WaitForSingleObject(process, 1000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("dialog helper remained alive: wait=%d, error=%v", state, err)
	}
	if err := scanner.Err(); err != nil || !ready {
		t.Fatalf("fixture did not verify its modal dialog: read=%v, wait=%v, context=%v", err, waitErr, ctx.Err())
	}
	if action == "CancelCleanup" {
		if !errors.Is(ctx.Err(), context.Canceled) || waitErr == nil || received {
			t.Fatal("cancellation did not terminate the open dialog")
		}
		return
	}
	if waitErr != nil || !received {
		t.Fatalf("self-owned dialog did not return the expected result: %v", waitErr)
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
	go func() { var b [1]byte; _, _ = os.Stdin.Read(b[:]); os.Exit(11) }()
	guard := time.AfterFunc(12*time.Second, func() { os.Exit(12) })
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
		if !ownedDialogClass(dialog, tid, pid, "#32770") || !win.IsWindowVisible(dialog) ||
			!dialogTextMatches(dialog, title) || !ownedDialogMessage(dialog, tid, pid) {
			return 0
		}
		ok, cancelButton := win.GetDlgItem(dialog, alertIDOK), win.GetDlgItem(dialog, alertIDCancel)
		ownedButton := func(button win.HWND) bool {
			return ownedDialogClass(button, tid, pid, "Button") && win.GetParent(button) == dialog && win.IsWindowVisible(button)
		}
		if !ownedButton(ok) || (twoButtons && !ownedButton(cancelButton)) ||
			(!twoButtons && cancelButton != 0 && win.IsWindowVisible(cancelButton)) {
			return 0
		}
		matched = true
		if _, err := fmt.Fprintln(os.Stdout, nonce+":ready"); err != nil {
			os.Exit(13)
		}
		switch action {
		case "Accept":
			queued = win.PostMessage(ok, win.BM_CLICK, 0, 0) != 0
		case "Cancel":
			queued = win.PostMessage(cancelButton, win.BM_CLICK, 0, 0) != 0
		case "TitlebarClose":
			queued = win.PostMessage(dialog, win.WM_SYSCOMMAND, win.SC_CLOSE, 0) != 0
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
