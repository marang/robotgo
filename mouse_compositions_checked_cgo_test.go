//go:build cgo

package robotgo

import (
	"math"
	"testing"
)

func TestCheckedScrollOriginDoesNotWrapOrSubstituteZero(t *testing.T) {
	for _, tc := range []struct {
		origin, delta int
		scale         float64
		want          int
		ok            bool
	}{
		{-7, 5, 1.5, -5, true}, // Truncate the scaled origin before adding.
		{0, 10, 0, 0, false},
		{0, 10, math.NaN(), 0, false},
		{0, 10, math.Inf(1), 0, false},
		{math.MaxInt32, 1, 1, 0, false},
		{math.MinInt32, 0, 1, 0, false},
		{math.MinInt32, 1, 1, -math.MaxInt32, true},
	} {
		got, ok := checkedScrollOrigin(tc.origin, tc.delta, tc.scale)
		if got != tc.want || ok != tc.ok {
			t.Errorf("origin %d, delta %d, scale %v: got (%d,%v), want (%d,%v)", tc.origin, tc.delta, tc.scale, got, ok, tc.want, tc.ok)
		}
	}
}
