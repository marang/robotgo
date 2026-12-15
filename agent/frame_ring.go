package agent

import (
	"context"
	"image"
	"sync"
	"time"

	robotgo "go.izoone.com/robotgo"
)

type damageFrame struct {
	image      *image.RGBA
	capturedAt time.Time
	damage     image.Rectangle
	fullFrame  bool
	backend    string
}

type damageFrameStream interface {
	NextFrame(waitDamage bool, timeout time.Duration) (damageFrame, bool, error)
	Wake()
	Close() error
}

type damageFrameSource interface {
	OpenDamageStream(displayID int) (damageFrameStream, error)
}

type waylandDamageStreamAdapter struct {
	stream *robotgo.WaylandDamageStream
}

func (a *waylandDamageStreamAdapter) NextFrame(waitDamage bool, timeout time.Duration) (damageFrame, bool, error) {
	frame, ok, err := a.stream.NextFrame(waitDamage, timeout)
	if err != nil || !ok {
		return damageFrame{}, ok, err
	}
	return damageFrame{
		image:      frame.Image,
		capturedAt: frame.CapturedAt,
		damage:     frame.Damage,
		fullFrame:  frame.FullFrame,
		backend:    robotgo.FeatureBackendWaylandScreencopy,
	}, true, nil
}

func (a *waylandDamageStreamAdapter) Wake()        { a.stream.Wake() }
func (a *waylandDamageStreamAdapter) Close() error { return a.stream.Close() }

func (robotGoDriver) OpenDamageStream(displayID int) (damageFrameStream, error) {
	stream, err := robotgo.OpenWaylandDamageStream(displayID)
	if err != nil {
		return nil, err
	}
	return &waylandDamageStreamAdapter{stream: stream}, nil
}

type ringSlot struct {
	pixels     *image.RGBA
	seq        uint64
	capturedAt time.Time
	damage     image.Rectangle
	fullFrame  bool
	backend    string
}

// frameRing maintains a bounded, policy-gated double/triple ring buffer of
// damage-committed frames for sub-5ms latest-frame views and event-driven
// region-change / stability waits. Every slot is deterministically zeroed on
// rotation and close (AGENTS.md §8).
type frameRing struct {
	displayID int
	bounds    displayBounds
	stream    damageFrameStream
	now       func() time.Time

	mu       sync.Mutex
	slots    []ringSlot
	head     int
	seq      uint64
	notifyCh chan struct{}
	closed   bool

	stopCh chan struct{}
	doneCh chan struct{}
}

func newFrameRing(displayID int, bounds displayBounds, slotCount int, stream damageFrameStream, nowFn func() time.Time) *frameRing {
	if slotCount < 2 {
		slotCount = defaultAgentDamageRingSlots
	}
	if slotCount > maxAgentDamageRingSlots {
		slotCount = maxAgentDamageRingSlots
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	r := &frameRing{
		displayID: displayID,
		bounds:    bounds,
		stream:    stream,
		now:       nowFn,
		slots:     make([]ringSlot, slotCount),
		head:      -1,
		notifyCh:  make(chan struct{}),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	go r.produce()
	return r
}

func (r *frameRing) produce() {
	defer close(r.doneCh)
	defer func() {
		_ = r.stream.Close()
		r.mu.Lock()
		r.closed = true
		close(r.notifyCh)
		r.notifyCh = make(chan struct{})
		r.mu.Unlock()
	}()

	waitDamage := false
	for {
		select {
		case <-r.stopCh:
			return
		default:
		}
		frame, ok, err := r.stream.NextFrame(waitDamage, 500*time.Millisecond)
		if err != nil {
			if frame.image != nil {
				clear(frame.image.Pix)
			}
			return
		}
		if !ok || frame.image == nil {
			continue
		}
		waitDamage = true
		r.commit(frame)
	}
}

func (r *frameRing) commit(frame damageFrame) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		if frame.image != nil {
			clear(frame.image.Pix)
		}
		return
	}
	nextIdx := (r.head + 1) % len(r.slots)
	if old := r.slots[nextIdx].pixels; old != nil {
		clear(old.Pix)
		r.slots[nextIdx].pixels = nil
	}
	r.seq++
	capturedAt := frame.capturedAt
	if capturedAt.IsZero() {
		capturedAt = r.now().UTC()
	}
	r.slots[nextIdx] = ringSlot{
		pixels:     frame.image,
		seq:        r.seq,
		capturedAt: capturedAt,
		damage:     frame.damage,
		fullFrame:  frame.fullFrame,
		backend:    frame.backend,
	}
	r.head = nextIdx
	close(r.notifyCh)
	r.notifyCh = make(chan struct{})
	r.mu.Unlock()
}

func (r *frameRing) latestSnapshot(region CaptureRegion, after time.Time) (*image.RGBA, uint64, time.Time, string, bool) {
	if r == nil || region.DisplayID != r.displayID {
		return nil, 0, time.Time{}, "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.head < 0 {
		return nil, 0, time.Time{}, "", false
	}
	slot := r.slots[r.head]
	if slot.pixels == nil {
		return nil, 0, time.Time{}, "", false
	}
	if !after.IsZero() && !slot.capturedAt.After(after) {
		return nil, 0, time.Time{}, "", false
	}
	src := slot.pixels
	localX := region.X - r.bounds.x
	localY := region.Y - r.bounds.y
	if localX < 0 || localY < 0 || localX+region.Width > src.Bounds().Dx() || localY+region.Height > src.Bounds().Dy() {
		return nil, 0, time.Time{}, "", false
	}
	out := image.NewRGBA(image.Rect(0, 0, region.Width, region.Height))
	rowBytes := region.Width * 4
	for y := 0; y < region.Height; y++ {
		srcOff := (localY+y)*src.Stride + localX*4
		dstOff := y * out.Stride
		copy(out.Pix[dstOff:dstOff+rowBytes], src.Pix[srcOff:srcOff+rowBytes])
	}
	return out, slot.seq, slot.capturedAt, slot.backend, true
}

func (r *frameRing) currentSeq() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	seq := r.seq
	r.mu.Unlock()
	return seq
}

func (r *frameRing) damageIntersectsRegion(damage image.Rectangle, fullFrame bool, region CaptureRegion) bool {
	if r == nil || region.DisplayID != r.displayID {
		return true
	}
	if fullFrame || damage.Empty() {
		return true
	}
	local := image.Rect(
		region.X-r.bounds.x,
		region.Y-r.bounds.y,
		region.X-r.bounds.x+region.Width,
		region.Y-r.bounds.y+region.Height,
	)
	return !damage.Intersect(local).Empty()
}

func (r *frameRing) waitNext(ctx context.Context, afterSeq uint64, interruptCh <-chan struct{}) (uint64, image.Rectangle, bool, bool, error) {
	if r == nil {
		return 0, image.Rectangle{}, false, false, nil
	}
	for {
		r.mu.Lock()
		if r.closed {
			r.mu.Unlock()
			return 0, image.Rectangle{}, false, false, nil
		}
		if r.seq > afterSeq && r.head >= 0 {
			slot := r.slots[r.head]
			r.mu.Unlock()
			return slot.seq, slot.damage, slot.fullFrame, true, nil
		}
		ch := r.notifyCh
		r.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return 0, image.Rectangle{}, false, false, ctx.Err()
		case <-interruptCh:
			return 0, image.Rectangle{}, false, false, ErrInterrupted
		}
	}
}

func (r *frameRing) close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.stopCh)
	}
	r.mu.Unlock()

	r.stream.Wake()
	<-r.doneCh

	r.mu.Lock()
	for i := range r.slots {
		if r.slots[i].pixels != nil {
			clear(r.slots[i].pixels.Pix)
			r.slots[i].pixels = nil
		}
	}
	r.head = -1
	r.mu.Unlock()
}

func (s *Session) ensureDamageRing(ctx context.Context, displayID int) *frameRing {
	if !s.policy.EnableDamageRing || displayID != s.policy.DamageRingDisplayID {
		return nil
	}
	s.ringMu.Lock()
	if s.frameRing != nil {
		ring := s.frameRing
		s.ringMu.Unlock()
		return ring
	}
	if s.ringInitTried {
		s.ringMu.Unlock()
		return nil
	}
	s.ringInitTried = true
	s.ringMu.Unlock()

	source, ok := s.driver.(damageFrameSource)
	if !ok {
		return nil
	}
	bounds, err := s.driverDisplayBounds(ctx, displayID)
	if err != nil {
		return nil
	}
	stream, err := source.OpenDamageStream(displayID)
	if err != nil {
		return nil
	}
	ring := newFrameRing(displayID, bounds, int(s.policy.DamageRingSlots), stream, s.now)

	s.ringMu.Lock()
	if s.readsClosed || s.ctx.Err() != nil {
		s.ringMu.Unlock()
		ring.close()
		return nil
	}
	s.frameRing = ring
	s.ringMu.Unlock()
	return ring
}

func (s *Session) closeDamageRing() {
	s.ringMu.Lock()
	ring := s.frameRing
	s.frameRing = nil
	s.ringInitTried = true
	s.ringMu.Unlock()
	if ring != nil {
		ring.close()
	}
}
