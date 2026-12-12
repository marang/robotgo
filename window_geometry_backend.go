//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"math"
)

func (rect compositorWindowRect) publicRect() Rect {
	return Rect{
		Point: Point{X: rect.X, Y: rect.Y},
		Size:  Size{W: rect.W, H: rect.H},
	}
}

func validateWindowRect(operation string, rect Rect) (Rect, error) {
	if rect.W <= 0 || rect.H <= 0 {
		return Rect{}, fmt.Errorf(
			"%w: %s returned invalid size %dx%d",
			errWindowGeometryUnavailable,
			operation,
			rect.W,
			rect.H,
		)
	}
	return rect, nil
}

func checkedWindowCoordinate(base, relative int) (int, error) {
	if relative > 0 && base > math.MaxInt-relative {
		return 0, errors.New("integer overflow")
	}
	if relative < 0 && base < math.MinInt-relative {
		return 0, errors.New("integer underflow")
	}
	return base + relative, nil
}
