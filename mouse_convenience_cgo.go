//go:build cgo

package robotgo

// Drag is the legacy unchecked native drag to (x, y).
//
// Deprecated: use [DragE] to report acquisition, movement and release errors.
func Drag(x, y int, args ...string) {
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	button := "left"
	if len(args) > 0 {
		button = args[0]
	}
	if checkedPortalPressBlocked(button) {
		return
	}
	server := selectedDisplayServer()
	_, err := runNativeMouseOperation(server, func() error {
		x, y = moveScaleLocked(x, y)
		nativeDragMouse(x, y, button)
		return nil
	})
	if err != nil {
		return
	}
	MilliSleep(currentMouseDelay())
}

// DragSmooth drag the mouse like smooth to (x, y)
//
// Examples:
//
//	robotgo.DragSmooth(10, 10)
//
// Deprecated: use [DragSmoothE] for checked smooth dragging and cleanup.
func DragSmooth(x, y int, args ...interface{}) {
	dragSmoothWith(x, y, args, Toggle, MoveSmooth, MilliSleep)
}

func dragSmoothWith(x, y int, args []interface{}, toggle func(...interface{}) error, move func(int, int, ...interface{}) bool, wait func(int)) {
	if _, _, _, ok := parseSmoothMoveArguments(args); !ok {
		return
	}
	if err := toggle("left"); err != nil {
		return
	}
	wait(50)
	move(x, y, args...)
	if err := toggle("left", "up"); err != nil {
		return
	}
}

// MoveSmooth move the mouse smooth,
// moves mouse to x, y human like, with the mouse button up.
//
// robotgo.MoveSmooth(x, y int, low, high float64, mouseDelay int)
//
// Examples:
//
//	robotgo.MoveSmooth(10, 10)
//	robotgo.MoveSmooth(10, 10, 1.0, 2.0)
//
// Deprecated: use [MoveSmoothE] to distinguish invalid arguments from backend failure.
func MoveSmooth(x, y int, args ...interface{}) bool {
	lowDelay, highDelay, mouseDelay, ok := parseSmoothMoveArguments(args)
	if !ok {
		return false
	}
	unlockMouse := lockLinuxMouse()
	defer unlockMouse()
	server := selectedDisplayServer()
	var moved bool
	_, err := runNativeMouseOperation(server, func() error {
		x, y = moveScaleLocked(x, y)
		moved = nativeMoveMouseSmooth(x, y, lowDelay, highDelay)
		return nil
	})
	if err != nil {
		return false
	}
	MilliSleep(currentMouseDelay() + mouseDelay)
	return moved
}

// MoveArgs get the mouse relative args
func MoveArgs(x, y int) (int, int) {
	mx, my := Location()
	mx = mx + x
	my = my + y

	return mx, my
}

// MoveSmoothRelative moves the pointer smoothly by a relative offset.
//
// Deprecated: use [MoveSmoothRelativeE] to report observation or movement failure.
func MoveSmoothRelative(x, y int, args ...interface{}) {
	if _, _, _, ok := parseSmoothMoveArguments(args); !ok {
		return
	}
	withLegacyRelativeInputArgs(x, y, func(mx, my int) { MoveSmooth(mx, my, args...) })
}

func withLegacyRelativeInputArgs(x, y int, dispatch func(int, int)) {
	// Before Wayland pointer observation these wrappers passed x and y through.
	// Neither scroll units nor the native smoothing loop's cached input frame
	// should acquire a compositor-global origin as a side effect of LocationE.
	if waylandLocationSelected() {
		// With conflicting session markers the input backend can pick X11.
		// Do not submit a Wayland delta as an absolute X11 destination.
		if selectedDisplayServer() == DisplayServerWayland {
			dispatch(x, y)
		}
		return
	}
	dispatch(MoveArgs(x, y))
}

// MoveClick move and click the mouse
//
// robotgo.MoveClick(x, y int, button string, double bool)
//
// Examples:
//
//	robotgo.MouseSleep = 100
//	robotgo.MoveClick(10, 10)
//
// Deprecated: use [MoveClickE] to avoid clicking after a failed move.
func MoveClick(x, y int, args ...interface{}) {
	moveClickWith(x, y, args, MoveE, ClickE, MilliSleep)
}

// Legacy composites deliberately continue after failures. Keep their execution
// distinct from the fail-fast checked alternatives.
func moveClickWith(x, y int, args []interface{}, move func(int, int, ...int) error, click func(...interface{}) error, wait func(int)) {
	_ = move(x, y)
	wait(50)
	_ = click(args...)
}

// MovesClick move smooth and click the mouse
//
// Deprecated: use [MovesClickE] to avoid clicking after a failed smooth move.
func MovesClick(x, y int, args ...interface{}) {
	movesClickWith(x, y, args, MoveSmooth, ClickE, MilliSleep)
}

func movesClickWith(x, y int, args []interface{}, move func(int, int, ...interface{}) bool, click func(...interface{}) error, wait func(int)) {
	move(x, y)
	wait(50)
	_ = click(args...)
}

// ScrollDir scroll the mouse with direction to (x, "up")
// supported: "up", "down", "left", "right"
//
// Examples:
//
//	robotgo.ScrollDir(10, "down")
//	robotgo.ScrollDir(10, "up")
func ScrollDir(x int, direction ...interface{}) {
	d, err := parseScrollDirection(direction)
	if err != nil {
		return
	}

	if d == "down" {
		Scroll(0, -x)
	}
	if d == "up" {
		Scroll(0, x)
	}

	if d == "left" {
		Scroll(x, 0)
	}
	if d == "right" {
		Scroll(-x, 0)
	}
	// MilliSleep(MouseSleep)
}

// ScrollSmooth scroll the mouse smooth,
// default scroll 5 times and sleep 100 millisecond
//
// robotgo.ScrollSmooth(toy, num, sleep, tox)
//
// Examples:
//
//	robotgo.ScrollSmooth(-10)
//	robotgo.ScrollSmooth(-10, 6, 200, -10)
//
// Deprecated: use [ScrollSmoothE] to validate repetitions and stop on failure.
func ScrollSmooth(to int, args ...int) {
	scrollSmoothWith(to, args, ScrollE, MilliSleep, currentMouseDelay)
}

func scrollSmoothWith(to int, args []int, scroll func(int, int, ...int) error, wait func(int), mouseDelay func() int) {
	i := 0
	num := 5
	if len(args) > 0 {
		num = args[0]
	}
	tm := 100
	if len(args) > 1 {
		tm = args[1]
	}
	tox := 0
	if len(args) > 2 {
		tox = args[2]
	}

	for {
		_ = scroll(tox, to)
		wait(tm)
		i++
		if i == num {
			break
		}
	}
	wait(mouseDelay())
}

// ScrollRelative scroll mouse with relative
//
// Examples:
//
//	robotgo.ScrollRelative(10, 10)
//
// Deprecated: use [ScrollRelativeE] to report observation and scrolling failures.
func ScrollRelative(x, y int, args ...int) {
	withLegacyRelativeInputArgs(x, y, func(mx, my int) { Scroll(mx, my, args...) })
}
