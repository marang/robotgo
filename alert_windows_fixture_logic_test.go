//go:build windowsintegration

package robotgo

import "testing"

type windowsAlertFixtureButton uintptr

type windowsAlertFixtureStage uint32

const (
	windowsAlertStageTimerPending windowsAlertFixtureStage = iota
	windowsAlertStageActiveWindow
	windowsAlertStageDialogIdentity
	windowsAlertStageDialogMessage
	windowsAlertStageDialogControls
	windowsAlertStageActionQueued
	windowsAlertStageCount
)

const windowsAlertStageExitBase = 60
const windowsAlertLeaseLost = 11

func windowsAlertHasLeaseReceipt(exitCode int, gotResult bool) bool {
	return !gotResult && exitCode == windowsAlertLeaseLost
}

func TestWindowsAlertLeaseReceipt(t *testing.T) {
	for _, code := range []int{-1, 0, 1, windowsAlertLeaseLost, windowsAlertStageExitBase, windowsAlertStageExitBase + 5} {
		for _, result := range []bool{false, true} {
			if got := windowsAlertHasLeaseReceipt(code, result); got != (code == windowsAlertLeaseLost && !result) {
				t.Fatalf("unexpected lease receipt for exit=%d result=%t", code, result)
			}
		}
	}
}

func windowsAlertFixtureStageName(stage windowsAlertFixtureStage) string {
	switch stage {
	case windowsAlertStageTimerPending:
		return "timer-pending"
	case windowsAlertStageActiveWindow:
		return "active-window"
	case windowsAlertStageDialogIdentity:
		return "dialog-identity"
	case windowsAlertStageDialogMessage:
		return "dialog-message"
	case windowsAlertStageDialogControls:
		return "dialog-controls"
	case windowsAlertStageActionQueued:
		return "action-queued"
	default:
		return "unknown-stage"
	}
}

func windowsAlertFixtureStageForExitCode(code int) (string, bool) {
	stage := windowsAlertFixtureStage(code - windowsAlertStageExitBase)
	if code < windowsAlertStageExitBase || stage >= windowsAlertStageCount {
		return "", false
	}
	return windowsAlertFixtureStageName(stage), true
}

func selectWindowsAlertFixtureButtons(twoButtons bool, visible []windowsAlertFixtureButton,
	byOK, byCancel windowsAlertFixtureButton,
) (ok, cancel windowsAlertFixtureButton, matched bool) {
	if !twoButtons {
		if len(visible) == 1 {
			return visible[0], 0, true
		}
		return 0, 0, false
	}
	if len(visible) != 2 || byOK == 0 || byCancel == 0 || byOK == byCancel {
		return 0, 0, false
	}
	foundOK, foundCancel := false, false
	for _, button := range visible {
		foundOK = foundOK || button == byOK
		foundCancel = foundCancel || button == byCancel
	}
	if !foundOK || !foundCancel {
		return 0, 0, false
	}
	return byOK, byCancel, true
}

func TestSelectWindowsAlertFixtureButtons(t *testing.T) {
	const (
		first  windowsAlertFixtureButton = 101
		second windowsAlertFixtureButton = 202
		third  windowsAlertFixtureButton = 303
	)
	for _, tc := range []struct {
		name               string
		twoButtons         bool
		visible            []windowsAlertFixtureButton
		byOK, byCancel     windowsAlertFixtureButton
		wantOK, wantCancel windowsAlertFixtureButton
		wantMatch          bool
	}{
		{
			name:    "one button does not depend on implementation control ID",
			visible: []windowsAlertFixtureButton{first},
			wantOK:  first, wantMatch: true,
		},
		{
			name:    "one button rejects extras",
			visible: []windowsAlertFixtureButton{first, second},
		},
		{
			name:       "two buttons require exact ID controls",
			twoButtons: true,
			visible:    []windowsAlertFixtureButton{first, second},
			byOK:       first, byCancel: second,
			wantOK: first, wantCancel: second, wantMatch: true,
		},
		{
			name:       "two buttons reject missing ID control",
			twoButtons: true,
			visible:    []windowsAlertFixtureButton{first, second},
			byOK:       first,
		},
		{
			name:       "two buttons reject extra visible control",
			twoButtons: true,
			visible:    []windowsAlertFixtureButton{first, second, third},
			byOK:       first, byCancel: second,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotOK, gotCancel, got := selectWindowsAlertFixtureButtons(
				tc.twoButtons, tc.visible, tc.byOK, tc.byCancel,
			)
			if got != tc.wantMatch || gotOK != tc.wantOK || gotCancel != tc.wantCancel {
				t.Fatalf("selection = (%d, %d, %t), want (%d, %d, %t)",
					gotOK, gotCancel, got, tc.wantOK, tc.wantCancel, tc.wantMatch)
			}
		})
	}
}
