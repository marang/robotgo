//go:build darwin && !ios && !cgo && darwinintegration

package darwinalert

import (
	"errors"
	"os"
	"testing"
)

// CF's dialog is presented by a system service. The returned notification
// reference, not a process/window search, is the authority to dismiss it.
// This checks cancellation only; it does not stand in for a button response.
func TestPureGoDarwinAlertOwnedNotificationCancel(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION") != "1" {
		t.Skip("requires an explicitly isolated macOS GUI runner")
	}
	prior := appKitOnly.Load()
	t.Cleanup(func() { appKitOnly.Store(prior) })
	RequireAppKitForFixture()
	if unexpected, err := openNotificationFallback(); unexpected != nil || !errors.Is(err, ErrFixtureFallback) {
		if unexpected != nil {
			_ = unexpected.close()
		}
		t.Fatal("AppKit-only fixture must not acquire the system notification presenter")
	}
	f, err := openFoundation()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.close(); err != nil {
			t.Error(err)
		}
	}()
	// Unlike a production human-facing prompt, the fixture has a nonzero
	// server-side lifetime even if the runner terminates before our cleanup.
	ref, err := f.createNotification("RobotGo owned cancellation", "Synthetic test notification", "OK", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	defer f.release(ref)
	if err := f.cancel(ref); err != nil {
		t.Errorf("cancel exact owned CFUserNotification: %v", err)
		if err := f.cancel(ref); err != nil {
			t.Errorf("retry owned notification cleanup: %v", err)
		}
	}
}
