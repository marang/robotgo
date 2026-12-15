//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"time"
)

// OpenWaylandDamageStream opens an independent wlr-screencopy copy_with_damage
// stream for the selected output. On non-Wayland sessions or builds without
// -tags wayland, it returns ErrNotSupported.
func OpenWaylandDamageStream(displayID int) (*WaylandDamageStream, error) {
	if runtime.GOOS != "linux" || selectedDisplayServer() != DisplayServerWayland || !nativeScreencopyReady() {
		return nil, fmt.Errorf("%w: Wayland copy_with_damage stream requires native Wayland screencopy", ErrNotSupported)
	}
	handle, code := nativeOpenWaylandDamageStream(displayID)
	if handle == nil {
		return nil, waylandErr(code)
	}
	return &WaylandDamageStream{handle: handle}, nil
}

// NextFrame fetches the next frame from the damage stream. When waitDamage is
// false, the compositor copies immediately; when true, it blocks at 0 FPS until
// pixel damage occurs, timeout elapses (returning ok=false, err=nil), or Close
// wakes the stream.
func (s *WaylandDamageStream) NextFrame(waitDamage bool, timeout time.Duration) (WaylandDamageFrame, bool, error) {
	if s == nil {
		return WaylandDamageFrame{}, false, ErrNotSupported
	}
	s.mu.Lock()
	if s.closed || s.handle == nil {
		s.mu.Unlock()
		return WaylandDamageFrame{}, false, errors.New("robotgo: Wayland damage stream is closed")
	}
	if s.inFlight {
		s.mu.Unlock()
		return WaylandDamageFrame{}, false, errors.New("robotgo: Wayland damage stream read already in progress")
	}
	handle := s.handle.(nativeWaylandDamageHandle)
	doneCh := make(chan struct{})
	s.inFlight = true
	s.doneCh = doneCh
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.inFlight = false
		s.doneCh = nil
		close(doneCh)
		s.mu.Unlock()
	}()

	timeoutMS := int32(timeout.Milliseconds())
	if timeoutMS <= 0 {
		timeoutMS = 1000
	}
	rgba, w, h, dx, dy, dw, dh, full, status, code := nativeNextWaylandDamageFrame(handle, waitDamage, timeoutMS)
	if status == 0 {
		return WaylandDamageFrame{}, false, nil
	}
	if status < 0 || len(rgba) == 0 || w <= 0 || h <= 0 {
		return WaylandDamageFrame{}, false, waylandErr(code)
	}
	s.mu.Lock()
	s.seq++
	seq := s.seq
	s.mu.Unlock()
	img := &image.RGBA{
		Pix:    rgba,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	return WaylandDamageFrame{
		Image:      img,
		Sequence:   seq,
		CapturedAt: time.Now().UTC(),
		Damage:     image.Rect(dx, dy, dx+dw, dy+dh),
		FullFrame:  full,
	}, true, nil
}

// Wake interrupts an in-flight NextFrame wait without closing the stream handle yet.
func (s *WaylandDamageStream) Wake() {
	if s == nil {
		return
	}
	s.mu.Lock()
	handle, ok := s.handle.(nativeWaylandDamageHandle)
	s.mu.Unlock()
	if ok && handle != nil {
		nativeWakeWaylandDamageStream(handle)
	}
}

// Close wakes any waiting NextFrame call, waits for it to exit, zeroes and
// unmaps pooled SHM memory, and disconnects the Wayland client.
func (s *WaylandDamageStream) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	handle, _ := s.handle.(nativeWaylandDamageHandle)
	doneCh := s.doneCh
	s.mu.Unlock()

	if handle != nil {
		nativeWakeWaylandDamageStream(handle)
	}
	if doneCh != nil {
		<-doneCh
	}
	s.mu.Lock()
	h, _ := s.handle.(nativeWaylandDamageHandle)
	s.handle = nil
	s.mu.Unlock()
	if h != nil {
		nativeCloseWaylandDamageStream(h)
	}
	return nil
}
