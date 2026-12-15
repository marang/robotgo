//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"time"
)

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
		CapturedAt: time.Now(),
		Damage:     image.Rect(dx, dy, dx+dw, dy+dh),
		FullFrame:  full,
	}, true, nil
}

// Wake permanently signals shutdown to an in-flight NextFrame wait without
// destroying the underlying handle yet. Close must still be called to release
// Wayland and SHM resources.
func (s *WaylandDamageStream) Wake() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if handle, ok := s.handle.(nativeWaylandDamageHandle); ok && handle != nil {
		// wake_fd[1] is O_NONBLOCK so calling under s.mu cannot block and
		// prevents any use-after-free race with Close().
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
	if handle != nil {
		nativeWakeWaylandDamageStream(handle)
	}
	s.mu.Unlock()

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
