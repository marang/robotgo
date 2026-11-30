//go:build linux

package x11input

import (
	"errors"
	"testing"
	"time"
)

func TestCheckedMoveClickRetainsItsDisplayTargetAndOtherHolds(t *testing.T) {
	const delay = 17 * time.Millisecond
	for _, mode := range []string{"display changed after move", "pointer confined", "failed grab", "display changed between clicks", "success"} {
		t.Run(mode, func(t *testing.T) {
			server := newFakeX11Server()
			display := ":synthetic"
			b := newFakeBackend(server, func() string { return display })
			defer closeCheckedTestBackend(t, b)
			if err := b.Toggle(ButtonRight, true); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("mock grab failed")
			server.ignoreMotion = mode == "pointer confined"
			b.config.Sleep = func(d time.Duration) {
				switch {
				case mode == "display changed after move" && d == delay, mode == "display changed between clicks" && d == x11DoubleClickGap:
					display = ":other"
				case mode == "failed grab" && d == delay:
					server.grabErr = failure
				}
			}
			p := MoveClickPlan{X: 18, Y: 24, Button: ButtonLeft, Double: mode == "display changed between clicks", Smooth: mode == "pointer confined", BeforeClick: delay}
			err := b.MoveClickChecked(p, func() (string, error) { return display, nil })
			wantPresses := 1 // only the original right-button press
			switch mode {
			case "success":
				wantPresses++
				if err != nil {
					t.Fatal(err)
				}
			case "display changed between clicks":
				wantPresses++
				if !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
			case "display changed after move":
				if !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
			case "failed grab":
				if !errors.Is(err, failure) {
					t.Fatal(err)
				}
			default:
				if err == nil {
					t.Fatal("reported success while pointer was confined")
				}
			}
			if server.buttonPresses != wantPresses || !server.buttons[ButtonRight] || len(server.connections) != 2 {
				t.Fatalf("wrong click destination/ownership: presses=%d held=%v connections=%d", server.buttonPresses, server.buttons, len(server.connections))
			}
			display, server.grabErr = ":synthetic", nil
			if err := b.Toggle(ButtonRight, false); err != nil {
				t.Fatal(err)
			}
		})
	}
}
