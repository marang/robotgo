//go:build !ios && !darwinintegration

package darwinalert

func openNotificationFallback() (*foundation, error) { return openFoundation() }

func recordFixtureAppKitStage(uint32) {}
