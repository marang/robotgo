package robotgo

import (
	"errors"
	"math"
	"slices"
	"testing"
)

func TestCheckedPublicCompositionsRejectBeforeInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"move-click", func() error { return MoveClickE(0, 0, 123) }},
		{"smooth-click", func() error { return MovesClickE(0, 0, 123) }},
		{"smooth-count", func() error { return ScrollSmoothE(1, 0) }},
		{"relative-delay", func() error { return ScrollRelativeE(0, 0, -1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err == nil || errors.Is(err, ErrNotSupported) {
				t.Fatalf("expected validation before backend selection: %v", err)
			}
		})
	}
}

func TestCheckedScrollWait(t *testing.T) {
	for _, tc := range []struct{ base, extra int }{{-1, 0}, {4, -1}, {math.MaxInt, 1}} {
		if _, err := checkedScrollWait(tc.base, []int{tc.extra}); err == nil {
			t.Fatalf("accepted base %d and per-event delay %d", tc.base, tc.extra)
		}
	}
	if got, err := checkedScrollWait(3, nil); err != nil || got != 13 {
		t.Fatalf("default wait %d, %v; want 3+10ms", got, err)
	}
}

func TestCheckedMoveThenClickStopsAtFirstFailure(t *testing.T) {
	failure := errors.New("synthetic input refusal")
	for _, tc := range []struct {
		name              string
		args              []interface{}
		moveErr, clickErr error
		want              []string
	}{
		{"invalid-options", []interface{}{123}, nil, nil, nil},
		{"move-fails", nil, failure, nil, []string{"move"}},
		{"click-fails", nil, nil, failure, []string{"move", "delay", "gap", "click"}},
		{"succeeds", []interface{}{"right", true}, nil, nil, []string{"move", "delay", "gap", "click", "delay"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []string
			p, err := planCheckedMoveClick(-10, 23, tc.args, false, 3)
			if err == nil {
				if p.x != -10 || p.y != 23 || (tc.name == "succeeds" && (p.button != "right" || !p.double)) {
					t.Fatal("changed requested target or options")
				}
				err = p.run(func() error {
					events = append(events, "move")
					return tc.moveErr
				}, func() error {
					events = append(events, "click")
					return tc.clickErr
				}, func(ms int) error {
					switch ms {
					case 3:
						events = append(events, "delay")
					case 50:
						events = append(events, "gap")
					default:
						t.Fatalf("unexpected wait %d", ms)
					}
					return nil
				}, true)
			}
			if !slices.Equal(events, tc.want) || (err == nil) != (tc.name == "succeeds") ||
				((tc.moveErr != nil || tc.clickErr != nil) && !errors.Is(err, failure)) {
				t.Fatalf("events=%v, err=%v", events, err)
			}
		})
	}
}

func TestCheckedSmoothScrollValidatesAndStops(t *testing.T) {
	for _, args := range [][]int{{0}, {-2}, {2, -1}, {1, 2, 3, 4}} {
		if _, err := planSmoothScroll(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	p, err := planSmoothScroll(nil)
	if err != nil || p != (smoothScrollPlan{repetitions: 5, interval: 100}) {
		t.Fatalf("default plan=%v, err=%v", p, err)
	}
	p, err = planSmoothScroll([]int{4, 12, -3})
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("synthetic scroll refusal")
	calls := 0
	var waits []int
	req := checkedScrollRequest{x: p.horizontal, y: 7, repetitions: p.repetitions, interval: p.interval}
	err = req.run(func() error {
		calls++
		if calls == 3 {
			return refused
		}
		return nil
	}, func(ms int) error {
		if ms != 0 {
			waits = append(waits, ms)
		}
		return nil
	})
	if !errors.Is(err, refused) || calls != 3 || !slices.Equal(waits, []int{12, 12}) {
		t.Fatalf("calls=%d waits=%v err=%v", calls, waits, err)
	}
}
