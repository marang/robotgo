//go:build cgo

package robotgo

import (
	"errors"
	inputportal "go.izoone.com/robotgo/input/portal"
	"testing"
)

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
