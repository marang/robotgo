//go:build cgo

package robotgo

import (
	"errors"
	"math"
	"runtime"
)

// Called only inside the admitted native mouse/display lease, immediately
// before delivery. No global pointer origin is read for Wayland.
func checkedRelativeScrollAxesLocked(server DisplayServer, x, y int) (int, int, error) {
	if runtime.GOOS == "linux" && server == DisplayServerWayland {
		return x, y, nil
	}
	mx, my, err := nativeCheckedSmoothLocation()
	if err != nil {
		return 0, 0, err
	}
	f, err := checkedSmoothNativeScaleLocked(server)
	if err != nil {
		return 0, 0, err
	}
	rx, okX := checkedScrollOrigin(mx, x, f)
	ry, okY := checkedScrollOrigin(my, y, f)
	if !okX || !okY {
		return 0, 0, errors.New("robotgo: relative scroll exceeds the native range")
	}
	return rx, ry, nil
}

func checkedScrollOrigin(origin, delta int, f float64) (int, bool) {
	scaled := math.Trunc(float64(origin) * f)
	if !(f > 0) || math.IsNaN(scaled) || scaled < math.MinInt32 || scaled > math.MaxInt32 ||
		delta < math.MinInt32 || delta > math.MaxInt32 {
		return 0, false
	}
	total := int64(scaled) + int64(delta)
	if total < -math.MaxInt32 || total > math.MaxInt32 {
		return 0, false
	}
	return int(total), true
}
