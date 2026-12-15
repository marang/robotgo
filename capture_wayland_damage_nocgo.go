//go:build !cgo

package robotgo

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// WaylandDamageStream streams Wayland frames on compositor pixel damage via
// zwlr_screencopy_frame_v1.copy_with_damage. In Pure-Go builds, opening a
// stream returns ErrNotSupported.
type WaylandDamageStream struct {
	mu     sync.Mutex
	closed bool
}

// OpenWaylandDamageStream returns ErrNotSupported in Pure-Go builds.
func OpenWaylandDamageStream(_ int) (*WaylandDamageStream, error) {
	return nil, fmt.Errorf("%w: Wayland copy_with_damage stream requires native CGO Wayland build", ErrNotSupported)
}

// NextFrame returns ErrNotSupported in Pure-Go builds.
func (s *WaylandDamageStream) NextFrame(_ bool, _ time.Duration) (WaylandDamageFrame, bool, error) {
	if s != nil {
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return WaylandDamageFrame{}, false, errors.New("robotgo: Wayland damage stream is closed")
		}
	}
	return WaylandDamageFrame{}, false, ErrNotSupported
}

// Wake is a no-op in Pure-Go builds.
func (s *WaylandDamageStream) Wake() {}

// Close marks the stream closed in Pure-Go builds.
func (s *WaylandDamageStream) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}
