//go:build cgo

package robotgo

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	inputportal "go.izoone.com/robotgo/input/portal"
)

func TestX11KeyboardCleanupRetriesOnlyFailedPhysicalKeys(t *testing.T) {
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
	bin := filepath.Join(t.TempDir(), "teardown")
	args := append(compiler[1:], "-std=gnu11", "-ffunction-sections", "-Wl,--gc-sections",
		"testdata/x11_keyboard_teardown.c", "-lX11", "-lXtst", "-lm", "-o", bin)
	if out, err := exec.CommandContext(ctx, compiler[0], args...).CombinedOutput(); err != nil {
		t.Fatalf("compile: %s: %v", out, err)
	}
	if out, err := exec.CommandContext(ctx, bin).CombinedOutput(); err != nil {
		t.Fatalf("run: %s: %v", out, err)
	}
}

func TestMainDisplayCleanupAttemptsBothDevicesBeforeRebind(t *testing.T) {
	keyErr := errors.New("key release failed")
	var calls string
	result := finishMainDisplayOwnership(
		func() error { calls += "p"; return ErrInputReleasePending },
		func() error { calls += "k"; return keyErr },
		func() error { calls += "d"; return nil },
	)
	if calls != "pk" || !errors.Is(result, keyErr) || !errors.Is(result, ErrInputReleasePending) {
		t.Fatalf("cleanup calls=%s, result=%v", calls, result)
	}
}

func TestCheckedWaylandCloseJoinsPortalAndDeviceErrors(t *testing.T) {
	s := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	portalErr, pointerErr := errors.New("portal close"), errors.New("pointer release")
	s.closeErr = portalErr
	// Stand in for an owned keyboard whose virtual device must be destroyed
	// even when BOTH previous cleanup phases failed.
	id := keyboardHoldID{keysym: 1234}
	previous, found := keyboardHolds[id]
	keyboardHolds[id] = keyboardHold{backend: persistentInputBackendNative, server: DisplayServerWayland}
	t.Cleanup(func() {
		if found {
			keyboardHolds[id] = previous
		} else {
			delete(keyboardHolds, id)
		}
	})
	err := closeWaylandInputChecked(func() error {
		remoteDesktopInputPending.Lock()
		defer remoteDesktopInputPending.Unlock()
		if remoteDesktopInputPending.closing == 0 {
			t.Fatal("portal admission reopened before device teardown")
		}
		return pointerErr
	})
	if !errors.Is(err, portalErr) || !errors.Is(err, pointerErr) {
		t.Fatal(err)
	}
	if _, held := keyboardHolds[id]; held {
		t.Fatal("keyboard teardown bypassed after pointer release failure")
	}
}
