// Package pointerclick holds the validated native desktop move-and-click schedule.
package pointerclick

import (
	"errors"
	"time"
)

type Plan struct {
	X, Y                int
	Button              string
	Double, Smooth      bool
	LowDelay, HighDelay float64
	BeforeClick         time.Duration
}

// ErrReleasePending means a successfully acquired button is still owned.
var ErrReleasePending = errors.New("owned click button release remains pending")

// Pulses follows a successful move under the caller's device lock. The
// checked callback must verify ownership and destination for each press.
func (p Plan) Pulses(sleep func(time.Duration), gap time.Duration, pulse func(int) error) error {
	if p.BeforeClick > 0 {
		sleep(p.BeforeClick)
	}
	if err := pulse(1); err != nil {
		return err
	}
	if p.Double {
		sleep(gap)
		return pulse(2)
	}
	return nil
}
