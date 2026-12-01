package robotgo

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"time"
)

const (
	checkedPointerWaylandSocket = "WAYLAND_SOCKET"
	checkedPointerSessionType   = "XDG_SESSION_TYPE"
	checkedPointerRuntimeDir    = "XDG_RUNTIME_DIR"
)

// A retained X11 resource may still be released on its original connection.
// New actions must not acquire X11 through conflicting Wayland markers.
func checkedMouseSelectorError(server DisplayServer) error {
	_, inherited := os.LookupEnv(checkedPointerWaylandSocket)
	if runtime.GOOS == "linux" && server == DisplayServerX11 &&
		(inherited || strings.EqualFold(strings.TrimSpace(os.Getenv(checkedPointerSessionType)), string(DisplayServerWayland))) {
		return fmt.Errorf("%w: cannot select X11 pointer input in a Wayland session", ErrNotSupported)
	}
	return nil
}

// MoveClickE moves to (x, y) and clicks only if the move succeeded. Invalid
// click options are rejected before the pointer moves. Shared X11, Windows
// and macOS input returns ErrNotSupported before moving or clicking.
func MoveClickE(x, y int, args ...interface{}) error {
	return checkedPublicMoveClick(x, y, args, false)
}

// MovesClickE performs a default smooth move and then a checked click.
// As with MoveClickE, the optional arguments configure only the click. It
// returns ErrNotSupported if absolute smoothing or button ownership cannot
// be verified.
func MovesClickE(x, y int, args ...interface{}) error {
	return checkedPublicMoveClick(x, y, args, true)
}

type checkedClickPlan struct {
	x, y   int
	button string
	double bool
	delay  int
	smooth *checkedSmoothMoveOptions
}

func planCheckedMoveClick(x, y int, args []interface{}, smooth bool, delay int) (checkedClickPlan, error) {
	name, double, err := parseClickArguments(args)
	if err != nil {
		return checkedClickPlan{}, err
	}
	if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
		return checkedClickPlan{}, errors.New("robotgo: mouse coordinates exceed the native range")
	}
	if !checkedMouseWait(delay) {
		return checkedClickPlan{}, errors.New("robotgo: mouse delay is not representable")
	}
	p := checkedClickPlan{x: x, y: y, button: name, double: double, delay: delay}
	if smooth {
		o, err := parseCheckedSmoothMove(nil, delay)
		if err != nil {
			return checkedClickPlan{}, err
		}
		p.smooth = &o
	}
	return p, nil
}

func checkedPublicMoveClick(x, y int, args []interface{}, smooth bool) error {
	p, err := planCheckedMoveClick(x, y, args, smooth, currentMouseDelay())
	if err != nil {
		return err
	}
	server := selectedDisplayServer()
	if err := checkedMouseSelectorError(server); err != nil {
		return err
	}
	return p.execute(server)
}

func (p checkedClickPlan) run(move, click func() error, wait func(int) error, native bool) error {
	if err := move(); err != nil {
		return err
	}
	delay := p.delay
	if p.smooth != nil {
		delay = p.smooth.postDelay
	}
	if err := wait(delay); err != nil {
		return err
	}
	if native {
		if err := wait(50); err != nil { // Established CGO inter-event pause.
			return err
		}
	}
	if err := click(); err != nil {
		return err
	}
	return wait(p.delay)
}

func waitCheckedPointer(ms int) error { MilliSleep(ms); return nil }

func checkedMouseWait(delay int) bool {
	return delay >= 0 && int64(delay) <= math.MaxInt64/int64(time.Millisecond)
}

func checkedScrollWait(mouseDelay int, args []int) (int, error) {
	extra, err := parseScrollDelay(args)
	if err != nil {
		return 0, err
	}
	if mouseDelay < 0 || extra > math.MaxInt-mouseDelay || !checkedMouseWait(mouseDelay+extra) {
		return 0, errors.New("robotgo: scroll delay is not representable")
	}
	return mouseDelay + extra, nil
}

// ScrollSmoothE scrolls vertically in steps, stopping on the first failure.
// Optional arguments are repetitions (default 5), interval in milliseconds
// (default 100) and horizontal distance per step (default 0). Shared core
// X11 returns ErrNotSupported because its wheel events use button presses.
func ScrollSmoothE(to int, args ...int) error {
	p, err := planSmoothScroll(args)
	if err != nil {
		return err
	}
	mouseDelay := currentMouseDelay()
	wait, err := checkedScrollWait(mouseDelay, nil)
	if err != nil {
		return err
	}
	req := checkedScrollRequest{x: p.horizontal, y: to, repetitions: p.repetitions, interval: p.interval, delay: wait}
	if runtimeCGOEnabled {
		req.tail = mouseDelay
	}
	return req.execute()
}

// ScrollRelativeE keeps the legacy build-specific coordinate contract: Pure-Go
// and native Wayland use wheel deltas directly; other CGO backends add the
// observed pointer position. A failed observation never becomes a zero origin.
// Shared core X11 returns ErrNotSupported before issuing wheel button presses.
func ScrollRelativeE(x, y int, args ...int) error {
	wait, err := checkedScrollWait(currentMouseDelay(), args)
	if err != nil {
		return err
	}
	return (checkedScrollRequest{x: x, y: y, repetitions: 1, delay: wait, relative: true}).execute()
}

func checkedScrollAxes(x, y int) error {
	// Portals reverse the axis sign before converting to signed 32-bit. Reject
	// values that cannot be represented in both directions before posting either axis.
	if x < -math.MaxInt32 || x > math.MaxInt32 || y < -math.MaxInt32 || y > math.MaxInt32 {
		return errors.New("robotgo: scroll distance exceeds the native range")
	}
	return nil
}

type smoothScrollPlan struct{ repetitions, interval, horizontal int }

func planSmoothScroll(args []int) (smoothScrollPlan, error) {
	p := smoothScrollPlan{repetitions: 5, interval: 100}
	if len(args) > 3 {
		return p, errors.New("robotgo: smooth scroll accepts only repetitions, interval and horizontal distance")
	}
	if len(args) > 0 {
		p.repetitions = args[0]
	}
	if len(args) > 1 {
		p.interval = args[1]
	}
	if len(args) > 2 {
		p.horizontal = args[2]
	}
	if p.repetitions <= 0 || !checkedMouseWait(p.interval) {
		return p, errors.New("robotgo: smooth scroll requires positive repetitions and a representable non-negative interval")
	}
	return p, nil
}
