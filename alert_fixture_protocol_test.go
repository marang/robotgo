package robotgo

import (
	"errors"
	"fmt"
	"testing"
)

const (
	darwinAlertControl   = "SwiftNativeControl"
	darwinAlertReceipt   = "owned alert dismissed\n"
	darwinControlReceipt = "owned Swift control dismissed\n"
	darwinAlertReady     = "owned alert ready; no click\n"
	darwinAlertLeaseLost = 22
	darwinWatchdogBase   = 60
	// Nine ordered stages, one private icon, one optional mode entry, two Swift-only markers.
	darwinAlertMaxProgress = 13
)

var darwinAlertStages = [...]string{
	"loading the fixture", "starting AppKit", "waiting for private application event",
	"presenter entered", "inspector entered", "modal identified",
	"visible content found", "matching labels found", "owned actions verified", "modal returned",
}

type darwinAlertProgress struct {
	stage                       int
	modalMode, init, call, icon bool
}

func (p darwinAlertProgress) String() string {
	return fmt.Sprintf("%s; owned app icon=%t, modal-mode entry=%t, Swift control initialized=%t, Swift control calling runModal=%t",
		darwinAlertStages[p.stage], p.icon, p.modalMode, p.init, p.call)
}

func parseDarwinAlertProgress(raw []byte, control bool) (p darwinAlertProgress, err error) {
	bad := errors.New("invalid or duplicate fixed progress marker")
	if len(raw) > darwinAlertMaxProgress {
		return p, bad
	}
	for _, b := range raw {
		switch b {
		case 0x43:
			if p.icon || p.stage != 2 {
				return p, bad
			}
			p.icon = true
		case 0x40:
			if p.modalMode || p.stage < 3 {
				return p, bad
			}
			p.modalMode = true
		case 0x41:
			if !control || p.init || p.stage < 3 || p.stage >= 7 {
				return p, bad
			}
			p.init = true
		case 0x42:
			if !p.init || p.call || p.stage >= 7 {
				return p, bad
			}
			p.call = true
		default:
			next := p.stage + 1
			if int(b) != next || next >= len(darwinAlertStages) || (next == 3 && !p.icon) ||
				(control && next == 7 && !p.call) {
				return p, bad
			}
			p.stage = next
		}
	}
	return p, nil
}

func darwinAlertExitReason(code int, err error) string {
	switch code {
	case 35:
		return "AppKit unavailable; system notification refused"
	case 39:
		return "private principal application class unavailable"
	case 40:
		return "accessory activation policy not established"
	case 41:
		return "private start event could not be created"
	case 42:
		return "process-private default alert icon unavailable"
	}
	product := [...]string{"no Go show callback", "Go show callback entered", "AppKit selected", "calling NSAlert.runModal", "NSAlert.runModal returned"}
	if i := code - darwinWatchdogBase; i >= 0 && i < len(product) {
		return "watchdog: " + product[i]
	}
	return fmt.Sprintf("exit %d (%v)", code, err)
}

func darwinAlertQualified(selection, receipt string, code int, p darwinAlertProgress) bool {
	switch selection {
	case darwinAlertControl:
		return code == 0 && p.stage == 9 && p.init && p.call && receipt == darwinControlReceipt
	case "Accept", "Reject", "Abort":
		return code == 0 && p.stage == 9 && !p.init && !p.call && receipt == darwinAlertReceipt
	case "CancelCleanup":
		return code == darwinAlertLeaseLost && p.stage == 8 && !p.init && !p.call && receipt == darwinAlertReady
	}
	return false
}

func TestDarwinAlertExitReason(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{
		{35, "AppKit unavailable; system notification refused"},
		{39, "private principal application class unavailable"},
		{40, "accessory activation policy not established"},
		{41, "private start event could not be created"},
		{42, "process-private default alert icon unavailable"},
		{darwinWatchdogBase, "watchdog: no Go show callback"},
		{darwinWatchdogBase + 3, "watchdog: calling NSAlert.runModal"},
		{darwinWatchdogBase + 4, "watchdog: NSAlert.runModal returned"},
		{darwinWatchdogBase + 5, "exit 65 (child stopped)"},
		{darwinAlertLeaseLost, "exit 22 (child stopped)"},
	} {
		if got := darwinAlertExitReason(tc.code, errors.New("child stopped")); got != tc.want {
			t.Errorf("exit %d: %q, want %q", tc.code, got, tc.want)
		}
	}
}

func TestDarwinAlertFixtureProtocol(t *testing.T) {
	// No AppKit, UI, network or timeouts; the negative cases must stay red
	// even when a native control or product returns a plausible status.
	product := []byte{1, 2, 0x43, 3, 0x40, 4, 5, 6, 7, 8, 9}
	control := []byte{1, 2, 0x43, 3, 0x41, 0x42, 4, 5, 6, 7, 8, 9}
	for _, tc := range []struct {
		name, selection, receipt string
		raw                      []byte
		code                     int
		want                     bool
	}{
		{"control", darwinAlertControl, darwinControlReceipt, control, 0, true},
		{"unbound icon", "Accept", darwinAlertReceipt, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}, 0, false},
		{"late icon", "Accept", darwinAlertReceipt, []byte{1, 2, 3, 0x43, 4, 5, 6, 7, 8, 9}, 0, false},
		{"duplicate icon", "Accept", darwinAlertReceipt, []byte{1, 2, 0x43, 0x43, 3, 4, 5, 6, 7, 8, 9}, 0, false},
		{"public", "Accept", darwinAlertReceipt, product, 0, true},
		{"lease loss", "CancelCleanup", darwinAlertReady, product[:len(product)-1], 22, true},
		{"no public control substitution", "Accept", darwinControlReceipt, control, 0, false},
		{"public cannot qualify native control", darwinAlertControl, darwinControlReceipt, product, 0, false},
		{"late control claims", darwinAlertControl, darwinControlReceipt, append(append([]byte{}, product...), 0x41, 0x42), 0, false},
		{"markers alone", "Reject", "", product, 0, false},
		{"watchdog never qualifies cleanup", "CancelCleanup", darwinAlertReady, product[:len(product)-1], 60, false},
		{"dismissal is not owner loss", "CancelCleanup", darwinAlertReady, product, 22, false},
		{"trailing data", "CancelCleanup", darwinAlertReady + "x", product[:len(product)-1], 22, false},
		{"incomplete", "Abort", darwinAlertReceipt, product[:4], 0, false},
		{"unknown marker", "Abort", darwinAlertReceipt, []byte{1, 254}, 0, false},
		{"duplicate marker", "Accept", darwinAlertReceipt, append(append([]byte{}, product...), 9), 0, false},
		{"oversize frame", darwinAlertControl, darwinControlReceipt, make([]byte, darwinAlertMaxProgress+1), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := parseDarwinAlertProgress(tc.raw, tc.selection == darwinAlertControl)
			if got := err == nil && darwinAlertQualified(tc.selection, tc.receipt, tc.code, p); got != tc.want {
				t.Fatalf("qualified = %t, want %t", got, tc.want)
			}
		})
	}
}
