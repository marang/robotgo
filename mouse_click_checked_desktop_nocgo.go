//go:build !cgo && (darwin || windows)

package robotgo

import (
	"errors"
	"time"

	"go.izoone.com/robotgo/internal/pointerclick"
)

func checkedDesktopMoveClick(p checkedClickPlan, run func(pointerclick.Plan) error, translate func(error) error) error {
	wait := p.delay
	plan := pointerclick.Plan{X: p.x, Y: p.y, Button: p.button, Double: p.double}
	if p.smooth != nil {
		wait = p.smooth.postDelay
		plan.Smooth, plan.LowDelay, plan.HighDelay = true, p.smooth.low, p.smooth.high
	}
	plan.BeforeClick = time.Duration(wait) * time.Millisecond
	err := translate(run(plan))
	if err != nil {
		if errors.Is(err, pointerclick.ErrReleasePending) {
			return errors.Join(ErrInputReleasePending, err)
		}
		return err
	}
	return waitCheckedPointer(p.delay)
}
