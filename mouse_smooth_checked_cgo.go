//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"math"
	"runtime"
)

type checkedNativeSmoothPlan struct {
	startX, startY, endX, endY int
	options                    checkedSmoothMoveOptions
	waylandDelta               bool
}

var errWaylandAbsoluteSmoothing = fmt.Errorf("%w: absolute smoothing requires an observed Wayland pointer position", ErrNotSupported)

func checkedSmoothNativeScaleLocked(server DisplayServer) (float64, error) {
	if !currentScale() && runtime.GOOS != "windows" {
		return 1, nil
	}
	if runtime.GOOS == "linux" && server == DisplayServerWayland {
		return 0, fmt.Errorf("%w: Wayland does not expose a global pointer scale", ErrNotSupported)
	}
	// Do not replace a failed native scale query with the legacy fallback 1.
	f := sysScaleLocked(displayIdx())
	if !(f > 0) || math.IsInf(f, 0) {
		return 0, errors.New("robotgo: smooth pointer scale unavailable")
	}
	return f, nil
}

func checkedSmoothTarget(x, y int, scale float64, server DisplayServer) (int, int, error) {
	if !(scale > 0) || math.IsInf(scale, 0) {
		return 0, 0, errors.New("robotgo: invalid pointer scale")
	}
	low, high := float64(math.MinInt32), float64(math.MaxInt32)
	if runtime.GOOS == "linux" && server == DisplayServerX11 {
		low, high = math.MinInt16, math.MaxInt16
	}
	nx, ny := math.Trunc(float64(x)/scale), math.Trunc(float64(y)/scale)
	if nx < low || nx > high || ny < low || ny > high {
		return 0, 0, errors.New("robotgo: pointer target exceeds the native coordinate range")
	}
	return int(nx), int(ny), nil
}

func prepareSmoothNativeLocked(x, y int, relative bool, options checkedSmoothMoveOptions, server DisplayServer) (checkedNativeSmoothPlan, error) {
	p := checkedNativeSmoothPlan{options: options}
	if runtime.GOOS == "linux" && server == DisplayServerWayland && !relative {
		return p, errWaylandAbsoluteSmoothing
	}
	scale, err := checkedSmoothNativeScaleLocked(server)
	if err != nil {
		return p, err
	}
	p.endX, p.endY, err = checkedSmoothTarget(x, y, scale, server)
	if err != nil {
		return p, err
	}
	if runtime.GOOS == "linux" && server == DisplayServerWayland {
		// The interpolation domain is the delta itself, not a global position.
		// Only admit logical coordinates representable in the protocol's 24.8 format.
		const minDelta, maxDelta = math.MinInt32 / 256, math.MaxInt32 / 256
		if p.endX < minDelta || p.endX > maxDelta || p.endY < minDelta || p.endY > maxDelta {
			return p, errors.New("robotgo: relative smooth delta exceeds the native Wayland range")
		}
		p.waylandDelta = true
		return p, nil
	}
	p.startX, p.startY, err = nativeCheckedSmoothLocation()
	if err != nil {
		return p, err
	}
	if relative {
		p.endX, p.endY, err = checkedSmoothRelativeTarget(p.startX, p.startY, p.endX, p.endY, server)
		if err != nil {
			return p, err
		}
	}
	return p, nativeCheckSmoothEndpoint(p.endX, p.endY)
}

func checkedSmoothRelativeTarget(startX, startY, dx, dy int, server DisplayServer) (int, int, error) {
	x, y := int64(startX)+int64(dx), int64(startY)+int64(dy) // already checked native coordinates
	low, high := int64(math.MinInt32), int64(math.MaxInt32)
	if runtime.GOOS == "linux" && server == DisplayServerX11 {
		low, high = math.MinInt16, math.MaxInt16
	}
	if x < low || x > high || y < low || y > high {
		return 0, 0, errors.New("robotgo: relative smooth target exceeds the native coordinate range")
	}
	return int(x), int(y), nil
}

func platformSmoothMove(x, y int, relative bool, options checkedSmoothMoveOptions) error {
	unlock := lockLinuxMouse()
	defer unlock()
	server := selectedDisplayServer()
	if err := checkedMouseSelectorError(server); err != nil {
		return err
	}
	if runtime.GOOS == "linux" && server == DisplayServerWayland {
		// Neither the delta domain nor the unsupported absolute contract
		// needs to create a virtual pointer merely to reject an argument.
		p, err := prepareSmoothNativeLocked(x, y, relative, options, server)
		if err != nil {
			return err
		}
		_, err = runCheckedNativePointerOperation(server, p.run)
		return err
	}
	_, err := runCheckedNativePointerOperation(server, func() error {
		p, err := prepareSmoothNativeLocked(x, y, relative, options, server)
		if err != nil {
			return err
		}
		return p.run()
	})
	return err
}
