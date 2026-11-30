//go:build windows && !cgo && windowsintegration

package robotgo

import (
	"testing"

	"github.com/tailscale/win"
)

// Called only after the disposable runner, foreground HWND, idle buttons and
// adjacent synthetic client points have been verified by the shared fixture.
func exerciseWindowsOwnedMoveClick(t *testing.T, hwnd win.HWND, a, b win.POINT, checkOwner func(*testing.T), attempted *bool) {
	t.Helper()
	defer sendWindowsIntegrationMessageWithParam(t, hwnd, windowsIntegrationArmClicksMessage, 0)
	for i, target := range []win.POINT{b, a} {
		start := a
		if i == 1 {
			start = b
		}
		checkOwner(t)
		if x, y, err := LocationE(); err != nil || x != int(start.X) || y != int(start.Y) {
			t.Fatal("cursor left the owned client points")
		}
		local := target
		if !win.ScreenToClient(hwnd, &local) || local.X <= 0 || local.Y <= 0 || local.X >= 32768 || local.Y >= 32768 {
			t.Fatal("invalid fixture click point")
		}
		arm := uintptr(uint32(local.X) | uint32(local.Y)<<16)
		sendWindowsIntegrationMessageWithParam(t, hwnd, windowsIntegrationArmClicksMessage, arm)
		*attempted = true
		var err error
		count := uintptr(1)
		if i == 0 {
			err = MoveClickE(int(target.X), int(target.Y), "left")
		} else {
			count = 2
			err = MovesClickE(int(target.X), int(target.Y), "left", true)
		}
		if err != nil {
			t.Fatal(err)
		}
		waitForWindowsCondition(t, "button pulses at the exact owned client point", func() bool {
			got := sendWindowsIntegrationMessage(t, hwnd, windowsIntegrationQueryClicksMessage)
			if got&(1<<31) != 0 {
				t.Fatal("unexpected button order or destination at owned client")
			}
			return got == count*0x10001
		})
	}
}
