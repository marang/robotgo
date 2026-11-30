//go:build !ios && darwinintegration

package darwinalert

import (
	"errors"
	"sync/atomic"
)

var (
	appKitOnly         atomic.Bool
	ErrFixtureFallback = errors.New("AppKit fixture refused a system-owned notification")
)

// RequireAppKitForFixture is one-way and exists only in the integration build.
// The disposable child must not leave a service-owned dialog behind on exit.
func RequireAppKitForFixture() { appKitOnly.Store(true) }

func openNotificationFallback() (*foundation, error) {
	if appKitOnly.Load() {
		return nil, ErrFixtureFallback
	}
	return openFoundation()
}
