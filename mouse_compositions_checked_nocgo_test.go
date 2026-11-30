//go:build !cgo

package robotgo

import (
	"errors"
	"slices"
	"testing"
)

func TestCheckedPureGoClickDispatchesOneValidatedTransaction(t *testing.T) {
	zeroInputDelays(t)
	wantErr := errors.New("fixture transaction refused")
	for _, tc := range []struct {
		name            string
		smooth, invalid bool
		backendErr      error
	}{
		{"move", false, false, nil}, {"smooth", true, false, nil},
		{"backend-error", false, false, wantErr}, {"invalid-before-dispatch", true, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakePureGoInputBackend{operationErr: tc.backendErr}
			installFakePureGoInputBackend(t, b)
			run := MoveClickE
			if tc.smooth {
				run = MovesClickE
			}
			if tc.invalid {
				if err := run(2, 3, 123); err == nil || len(b.calls) != 0 {
					t.Fatalf("invalid input reached backend: calls=%v err=%v", b.calls, err)
				}
				return
			}
			err := run(2, 3, "right", true)
			if !errors.Is(err, tc.backendErr) || !slices.Equal(b.calls, []string{"checked-move-click"}) || len(b.clickPlans) != 1 {
				t.Fatalf("calls=%v plans=%v err=%v", b.calls, b.clickPlans, err)
			}
			p := b.clickPlans[0]
			if p.x != 2 || p.y != 3 || p.button != "right" || !p.double || (p.smooth != nil) != tc.smooth || p.delay != 0 {
				t.Fatalf("invalid dispatch plan: %+v", p)
			}
		})
	}
}
