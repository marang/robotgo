package robotgo

import (
	"errors"
	"strings"
	"testing"
)

func TestNativeAlertResult(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		wantAccepted bool
		wantError    bool
	}{
		{name: "accepted", status: nativeAlertAccepted, wantAccepted: true},
		{name: "rejected", status: nativeAlertRejected},
		{name: "failed", status: nativeAlertFailed, wantError: true},
		{name: "unknown", status: 42, wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			accepted, err := nativeAlertResult(test.status)
			if accepted != test.wantAccepted || (err != nil) != test.wantError {
				t.Fatalf(
					"nativeAlertResult(%d) = accepted %t, error %v; want accepted %t, error %t",
					test.status, accepted, err, test.wantAccepted, test.wantError,
				)
			}
		})
	}
}

func TestCheckedDesktopAlertPreservesValuesAndOutcome(t *testing.T) {
	nativeErr := errors.New("dialog unavailable")
	for _, tc := range []struct {
		name           string
		args           []string
		accept, cancel string
		accepted       bool
		err            error
	}{
		{"default", nil, "Ok", "", true, nil},
		{"reject", []string{"", "戻る"}, "Ok", "戻る", false, nil},
		{"backend-error", []string{"✓", "", "\x00ignored"}, "✓", "", false, nativeErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const title, message = "Grüße", "第一行\nSecond line 🚪"
			calls := 0
			got, err := checkedDesktopAlert(title, message, tc.args, func(ti, m, a, c string) (bool, error) {
				calls++
				if ti != title || m != message || a != tc.accept || c != tc.cancel {
					t.Fatal("dialog options or Unicode text changed")
				}
				return tc.accepted, tc.err
			})
			if calls != 1 || got != tc.accepted || !errors.Is(err, tc.err) {
				t.Fatalf("calls=%d accepted=%t err=%v", calls, got, err)
			}
		})
	}
}

func TestCheckedDesktopAlertRejectsInvalidTextBeforeOpening(t *testing.T) {
	for _, invalid := range []string{"private\x00rest", "private\xff"} {
		for i := 0; i < 4; i++ {
			values := [4]string{"title", "message", "ok", "cancel"}
			values[i] = invalid
			accepted, err := checkedDesktopAlert(values[0], values[1], values[2:], func(_, _, _, _ string) (bool, error) {
				t.Fatal("invalid text reached the dialog backend")
				return true, nil
			})
			if accepted || err == nil || strings.Contains(err.Error(), "private") {
				t.Fatalf("field %d: expected redacted error and no acceptance", i)
			}
		}
	}
}
