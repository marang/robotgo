package robotgo

import (
	"image"
	"sync"
	"time"
)

// WaylandDamageFrame is one frame committed by a WaylandDamageStream.
type WaylandDamageFrame struct {
	Image      *image.RGBA
	Sequence   uint64
	CapturedAt time.Time
	Damage     image.Rectangle
	FullFrame  bool
}

// WaylandDamageStream streams Wayland frames on compositor pixel damage via
// zwlr_screencopy_frame_v1.copy_with_damage, staying idle at 0 FPS when the
// output has no damage.
type WaylandDamageStream struct {
	mu       sync.Mutex
	handle   any
	seq      uint64
	closed   bool
	inFlight bool
	doneCh   chan struct{}
}
