package robotgo

import (
	"errors"
	"math"
	"testing"
)

func TestCheckedSmoothMoveValidatesBeforeMoving(t *testing.T) {
	for _, test := range []struct {
		args       []interface{}
		mouseDelay int
	}{
		{[]interface{}{1}, 0}, {[]interface{}{0, 1}, 0},
		{[]interface{}{math.NaN(), 1.0}, 0}, {[]interface{}{0.0, math.Inf(1)}, 0},
		{[]interface{}{2.0, 1.0}, 0}, {[]interface{}{0.0, 10001.0}, 0},
		{[]interface{}{0.0, 0.0, -1}, 0}, {nil, -1}, {nil, math.MaxInt},
	} {
		err := checkedSmoothMove(0, 0, false, test.args, test.mouseDelay,
			func(int, int, bool, checkedSmoothMoveOptions) error {
				t.Fatal("invalid options reached backend")
				return nil
			},
			func(int) { t.Fatal("invalid options slept") })
		if err == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
}

func TestCheckedSmoothMovePreservesOutcomeAndTiming(t *testing.T) {
	failure := errors.Join(ErrPermissionDenied, errors.New("test backend"))
	for _, outcome := range []error{nil, failure} {
		didMove, didWait := false, false
		err := checkedSmoothMove(-2, 7, true, []interface{}{0.5, 1.5, 4}, 11,
			func(x, y int, rel bool, opt checkedSmoothMoveOptions) error {
				didMove = true
				if x != -2 || y != 7 || !rel || opt.low != 0.5 || opt.high != 1.5 {
					t.Fatal("changed motion")
				}
				return outcome
			}, func(ms int) {
				didWait = true
				if !didMove || ms != 15 {
					t.Fatal("changed post-delay")
				}
			})
		if !didMove || didWait != (outcome == nil) || !errors.Is(err, outcome) {
			t.Fatalf("move=%v wait=%v err=%v", didMove, didWait, err)
		}
	}
}
