//go:build !cgo

package robotgo

import (
	"fmt"
	"time"
)

// OpenWaylandDamageStream returns ErrNotSupported in Pure-Go builds.
func OpenWaylandDamageStream(_ int) (*WaylandDamageStream, error) {
	return nil, fmt.Errorf("%w: Wayland copy_with_damage stream requires native CGO Wayland build", ErrNotSupported)
}

// NextFrame returns ErrNotSupported in Pure-Go builds.
func (s *WaylandDamageStream) NextFrame(_ bool, _ time.Duration) (WaylandDamageFrame, bool, error) {
	return WaylandDamageFrame{}, false, ErrNotSupported
}

// Wake is a no-op in Pure-Go builds.
func (s *WaylandDamageStream) Wake() {}

// Close is a no-op in Pure-Go builds.
func (s *WaylandDamageStream) Close() error { return nil }
