//go:build !ios && darwinintegration

package darwinalert

import (
	"errors"
	"sync/atomic"
)

var (
	appKitOnly         atomic.Bool
	fixtureStage       atomic.Uint32
	ErrFixtureFallback = errors.New("AppKit fixture refused a system-owned notification")
)

// RequireAppKitForFixture is one-way and exists only in the integration build.
// The disposable child must not leave a service-owned dialog behind on exit.
func RequireAppKitForFixture() { appKitOnly.Store(true) }

// FixtureAppKitStage is a fixed, content-free progress code for the child's watchdog.
func FixtureAppKitStage() uint32 { return fixtureStage.Load() }

func recordFixtureAppKitStage(stage uint32) {
	if appKitOnly.Load() {
		fixtureStage.Store(stage)
	}
}

func openNotificationFallback() (*foundation, error) {
	if appKitOnly.Load() {
		return nil, ErrFixtureFallback
	}
	return openFoundation()
}
