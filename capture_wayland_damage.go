package robotgo

import (
	"image"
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
