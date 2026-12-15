//go:build cgo && linux && wayland && test
// +build cgo,linux,wayland,test

package screen

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
	"golang.org/x/sys/unix"
)

const (
	mockModeStall            = 1
	mockModeFailAfterDmabuf  = 2
	mockModeRegistryStall    = 3
	mockModePixels           = 4
	mockModePixelsYInvert    = 5
	mockModePixelsYScale     = 6
	mockModePointer          = 7
	mockModeShmThenDmabuf    = 10
	mockModeDmabufThenShm    = 11
	mockModeDuplicateBuffer  = 12
	mockModeFailAfterShmCopy = 13
	mockModeShmVersionOne    = 14
	mockModeShmVersionTwo    = 15
)

func cleanupMockServer(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
		return
	case <-time.After(time.Second):
		stopMockServer()
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("mock Wayland server did not stop")
	}
}

func waitForMockServer(t *testing.T, runtimeDir, socket string) {
	t.Helper()
	path := filepath.Join(runtimeDir, socket)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("mock Wayland server did not create socket %q", path)
}

// TestScreencopyDmabuf ensures CaptureScreen handles linux_dmabuf/buffer_done events.
func TestScreencopyDmabuf(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendDmabuf)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	var maj, min uint32
	found := false
	filepath.Walk("/dev/dri", func(path string, info os.FileInfo, err error) error {
		if err != nil || found {
			return nil
		}
		if info.Mode()&os.ModeCharDevice != 0 && strings.HasPrefix(info.Name(), "renderD") {
			switch stat := info.Sys().(type) {
			case *syscall.Stat_t:
				maj = uint32(unix.Major(uint64(stat.Rdev)))
				min = uint32(unix.Minor(uint64(stat.Rdev)))
			default:
				return nil
			}
			found = true
		}
		return nil
	})
	if !found {
		t.Skip("no drm render node")
	}

	done := make(chan struct{})
	startMockServer(sock, maj, min, 0, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })

	waitForMockServer(t, dir, sock)

	bitmap, err := CaptureScreen()
	if err != nil {
		if errors.Is(err, robotgo.ErrDmabufImport) || errors.Is(err, robotgo.ErrDmabufMap) || errors.Is(err, robotgo.ErrDmabufDevice) || errors.Is(err, robotgo.ErrDmabufModifiers) {
			t.Skip("dmabuf allocation not available")
		}
		t.Fatalf("capture failed: %v", err)
	}
	t.Cleanup(func() { robotgo.FreeBitmap(bitmap) })
	if got := robotgo.LastBackend(); got != robotgo.BackendScreencopy {
		t.Fatalf("backend = %q, want %q", got, robotgo.BackendScreencopy)
	}

}

func TestScreencopyWlShm(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServer(sock, 0, 0, 0, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })

	waitForMockServer(t, dir, sock)

	bitmap, err := CaptureScreen()
	if err != nil {
		t.Fatalf("capture failed: %v", err)
	}
	t.Cleanup(func() { robotgo.FreeBitmap(bitmap) })
	if got := robotgo.LastBackend(); got != robotgo.BackendScreencopy {
		t.Fatalf("backend = %q, want %q", got, robotgo.BackendScreencopy)
	}

}

func TestScreencopyRejectsInvalidBufferMetadata(t *testing.T) {
	for _, test := range []struct {
		name                  string
		width, height, stride uint32
		dmabuf                bool
	}{
		{"short row", 1024, 2, 4, false},
		{"zero width", 0, 2, 4, false},
		{"zero height", 1, 0, 4, false},
		{"zero stride", 1, 1, 0, false},
		{"unsigned width", 0x80000000, 1, 4, false},
		{"unsigned height", 1, 0x80000000, 4, false},
		{"unsigned stride", 1, 1, 0x80000000, false},
		{"row overflow", 0x40000000, 1, 4, false},
		{"signed pool overflow", 1, 0x20000000, 4, false},
		{"product overflow", 1, 0x7fffffff, 0x7fffffff, false},
		{"dmabuf zero width", 0, 1, 0, true},
		{"dmabuf zero height", 1, 0, 0, true},
		{"dmabuf unsigned width", 0x80000000, 1, 0, true},
		{"dmabuf unsigned height", 1, 0x80000000, 0, true},
		{"dmabuf row overflow", 0x40000000, 1, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			const socket = "wl"
			t.Setenv("XDG_RUNTIME_DIR", dir)
			t.Setenv("WAYLAND_DISPLAY", socket)
			t.Setenv("DISPLAY", "")
			t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
			robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
			if test.dmabuf {
				robotgo.SetWaylandBackend(robotgo.WaylandBackendDmabuf)
			}
			t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
			done := make(chan struct{})
			startMockServerBufferMetadata(socket, test.width, test.height, test.stride, test.dmabuf, done)
			t.Cleanup(func() { cleanupMockServer(t, done) })
			waitForMockServer(t, dir, socket)
			bitmap, err := CaptureScreen()
			if bitmap != nil {
				robotgo.FreeBitmap(bitmap)
				t.Fatal("invalid buffer metadata produced a bitmap")
			}
			if !errors.Is(err, robotgo.ErrWaylandFailed) {
				t.Fatalf("invalid metadata error = %v, want explicit native failure", err)
			}
			cleanupMockServer(t, done)
			if pools, copies := mockBufferRequestCounts(); pools != 0 || copies != 0 {
				t.Fatalf("invalid metadata allocated a pool or copied: pools=%d copies=%d", pools, copies)
			}
			assertNoScreencopyMapping(t)
		})
	}
}

func assertNoScreencopyMapping(t *testing.T) {
	t.Helper()
	maps, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(maps), "memfd:robotgo-wl") {
		t.Fatal("capture left an SHM mapping behind")
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		target, _ := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if strings.Contains(target, "memfd:robotgo-wl") {
			t.Fatal("capture left an SHM file descriptor behind")
		}
	}
}

func TestScreencopyBufferAnnouncementsKeepSelectedOwnership(t *testing.T) {
	for _, mode := range []uint32{mockModeShmThenDmabuf, mockModeDmabufThenShm, mockModeDuplicateBuffer} {
		t.Run(map[uint32]string{mockModeShmThenDmabuf: "SHM then DMA-BUF", mockModeDmabufThenShm: "DMA-BUF then SHM", mockModeDuplicateBuffer: "duplicate SHM"}[mode], func(t *testing.T) {
			dir := t.TempDir()
			const socket = "wl"
			t.Setenv("XDG_RUNTIME_DIR", dir)
			t.Setenv("WAYLAND_DISPLAY", socket)
			t.Setenv("DISPLAY", "")
			t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
			robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
			t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
			done := make(chan struct{})
			startMockServerMode(socket, 0, 0, 0, mode, done)
			t.Cleanup(func() { cleanupMockServer(t, done) })
			waitForMockServer(t, dir, socket)
			bitmap, err := CaptureScreen()
			if bitmap != nil {
				robotgo.FreeBitmap(bitmap)
			}
			if mode == mockModeDuplicateBuffer {
				if bitmap != nil || err == nil {
					t.Fatal("duplicate selected buffer offer was accepted")
				}
			} else if bitmap == nil || err != nil {
				t.Fatalf("unselected metadata broke SHM capture: %v", err)
			}
			cleanupMockServer(t, done)
			want := uint32(1)
			if mode == mockModeDuplicateBuffer {
				want = 0
			}
			if pools, copies := mockBufferRequestCounts(); pools != want || copies != want {
				t.Fatalf("buffer requests = (%d,%d), want (%d,%d)", pools, copies, want, want)
			}
			if mode != mockModeDuplicateBuffer {
				robotgo.CloseWaylandCapture()
			}
			assertNoScreencopyMapping(t)
		})
	}
}

func TestScreencopyFailureAfterShmAllocationCleansMapping(t *testing.T) {
	dir := t.TempDir()
	const socket = "wl"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModeFailAfterShmCopy, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })
	waitForMockServer(t, dir, socket)
	bitmap, err := CaptureScreen()
	if bitmap != nil {
		robotgo.FreeBitmap(bitmap)
		t.Fatal("failed frame produced a bitmap")
	}
	if !errors.Is(err, robotgo.ErrWaylandFailed) {
		t.Fatalf("capture error = %v, want native failure", err)
	}
	cleanupMockServer(t, done)
	if pools, copies := mockBufferRequestCounts(); pools != 1 || copies != 1 {
		t.Fatalf("failure did not follow allocation/copy: pools=%d copies=%d", pools, copies)
	}
	assertNoScreencopyMapping(t)
}

func TestScreencopyLegacyShmProtocols(t *testing.T) {
	for _, test := range []struct {
		name string
		mode uint32
	}{{"version one", mockModeShmVersionOne}, {"version two", mockModeShmVersionTwo}} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			const socket = "wl"
			t.Setenv("XDG_RUNTIME_DIR", dir)
			t.Setenv("WAYLAND_DISPLAY", socket)
			t.Setenv("DISPLAY", "")
			t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
			robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
			t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
			done := make(chan struct{})
			startMockServerMode(socket, 0, 0, 0, test.mode, done)
			t.Cleanup(func() { cleanupMockServer(t, done) })
			waitForMockServer(t, dir, socket)
			bitmap, err := CaptureScreen()
			if bitmap != nil {
				robotgo.FreeBitmap(bitmap)
			}
			if bitmap == nil || err != nil {
				t.Fatalf("legacy SHM capture without buffer_done failed: %v", err)
			}
			cleanupMockServer(t, done)
			if pools, copies := mockBufferRequestCounts(); pools != 1 || copies != 1 {
				t.Fatalf("legacy SHM requests = (%d,%d), want (1,1)", pools, copies)
			}
			robotgo.CloseWaylandCapture()
			assertNoScreencopyMapping(t)
		})
	}
}

func TestScreencopyInvalidMetadataPreservesPortalFallback(t *testing.T) {
	dir := t.TempDir()
	const socket = "wl"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	t.Setenv("ROBOTGO_PORTAL_STUB_GREEN", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
	done := make(chan struct{})
	startMockServerBufferMetadata(socket, 1024, 2, 4, false, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })
	waitForMockServer(t, dir, socket)
	img, err := robotgo.CaptureImg()
	if err != nil {
		t.Fatal(err)
	}
	if robotgo.LastBackend() != robotgo.BackendPortal || color.RGBAModel.Convert(img.At(0, 0)).(color.RGBA).G != 0xff {
		t.Fatal("invalid native metadata did not use the existing portal fallback")
	}
	cleanupMockServer(t, done)
	if pools, copies := mockBufferRequestCounts(); pools != 0 || copies != 0 {
		t.Fatalf("invalid metadata allocated before fallback: pools=%d copies=%d", pools, copies)
	}
	assertNoScreencopyMapping(t)
}

func TestScreencopyYInvertPreservesLogicalCrop(t *testing.T) {
	for _, test := range []struct {
		name   string
		mode   uint32
		region [4]int
		want   [4]int
	}{
		{"normal full", mockModePixels, [4]int{0, 0, 4, 4}, [4]int{0, 0, 4, 4}},
		{"inverted full", mockModePixelsYInvert, [4]int{0, 0, 4, 4}, [4]int{0, 0, 4, 4}},
		{"inverted upper crop", mockModePixelsYInvert, [4]int{1, 0, 2, 2}, [4]int{1, 0, 2, 2}},
		{"inverted lower crop", mockModePixelsYInvert, [4]int{1, 2, 2, 2}, [4]int{1, 2, 2, 2}},
		{"inverted scaled crop", mockModePixelsYScale, [4]int{0, 1, 1, 1}, [4]int{0, 2, 2, 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			const socket = "robotgo-wl-pixels"
			t.Setenv("XDG_RUNTIME_DIR", dir)
			t.Setenv("WAYLAND_DISPLAY", socket)
			t.Setenv("DISPLAY", "")
			t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
			robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
			t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })
			done := make(chan struct{})
			startMockServerMode(socket, 0, 0, 0, test.mode, done)
			t.Cleanup(func() { cleanupMockServer(t, done) })
			waitForMockServer(t, dir, socket)
			img, err := robotgo.CaptureImg(test.region[:]...)
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != test.want[2] || img.Bounds().Dy() != test.want[3] {
				t.Fatalf("capture size = %v, want %dx%d", img.Bounds(), test.want[2], test.want[3])
			}
			for y := 0; y < test.want[3]; y++ {
				for x := 0; x < test.want[2]; x++ {
					want := color.RGBA{R: uint8(17 + (y+test.want[1])*31), G: uint8(5 + (x+test.want[0])*29), B: 73, A: 0xff}
					if got := color.RGBAModel.Convert(img.At(x, y)); got != want {
						t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, got, want)
					}
				}
			}
		})
	}
}

func TestNativeWaylandScrollDirections(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-wl-scroll"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModePointer, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandInput()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)
	for index, test := range []struct {
		direction string
		axis      uint32
		discrete  int32
	}{
		{"left", 1, -1}, {"right", 1, 1}, {"up", 0, -1}, {"down", 0, 1},
	} {
		robotgo.ScrollDir(1, test.direction)
		deadline := time.Now().Add(time.Second)
		for mockPointerFrameCount() < uint32(index+1) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := mockPointerFrameCount(); got != uint32(index+1) {
			t.Fatalf("%s frames = %d, want %d", test.direction, got, index+1)
		}
		sourceCount, source, value, discreteValue, discrete := mockPointerScroll(test.axis)
		const wheelSource = 0
		const fixedWheelStep = 15 * 256
		if sourceCount != uint32(index+1) || source != wheelSource || value != test.discrete*fixedWheelStep || discreteValue != value || discrete != test.discrete {
			t.Errorf("%s scroll = source(count=%d,value=%d), axis=%d, discrete(value=%d,count=%d); want wheel, value=%d, count=%d", test.direction, sourceCount, source, value, discreteValue, discrete, test.discrete*fixedWheelStep, test.discrete)
		}
	}
}

func TestScreencopyBitmapStringHelper(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl-bitmap-string"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServer(sock, 0, 0, 0, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })
	waitForMockServer(t, dir, sock)

	serialized, err := robotgo.CaptureBitmapStr()
	if err != nil {
		t.Fatalf("CaptureBitmapStr failed: %v", err)
	}
	decoded, err := robotgo.BitmapFromStr(serialized)
	if err != nil {
		t.Fatalf("BitmapFromStr failed: %v", err)
	}
	if decoded.Width <= 0 || decoded.Height <= 0 {
		t.Fatalf("decoded bitmap has invalid dimensions %dx%d", decoded.Width, decoded.Height)
	}
	if got := robotgo.LastBackend(); got != robotgo.BackendScreencopy {
		t.Fatalf("backend = %q, want %q", got, robotgo.BackendScreencopy)
	}
}

func TestScreencopyPortalFallback(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_PORTAL_STUB_GREEN", "1")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendDmabuf)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServer(sock, 0, 0, 1, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })

	waitForMockServer(t, dir, sock)

	img, err := robotgo.CaptureImg()
	if err != nil {
		t.Fatalf("capture failed: %v", err)
	}
	if robotgo.LastBackend() != robotgo.BackendPortal {
		t.Fatalf("portal fallback not selected (backend=%v)", robotgo.LastBackend())
	}
	r, g, b, _ := img.At(0, 0).RGBA()
	clr := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0}
	if clr.G != 0xff {
		t.Fatalf("portal backend active but stub pixel not observed (got %v)", img.At(0, 0))
	}

}

func TestScreencopyTimeoutIsBounded(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl-timeout"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServerMode(sock, 0, 0, 0, mockModeStall, done)
	t.Cleanup(func() {
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, sock)

	started := time.Now()
	bit, err := robotgo.CaptureScreen()
	if bit != nil {
		robotgo.FreeBitmap(bit)
	}
	if err == nil {
		t.Fatal("expected stalled compositor capture to fail")
	}
	if elapsed := time.Since(started); elapsed < 1500*time.Millisecond || elapsed > 4*time.Second {
		t.Fatalf("capture did not respect the configured timeout window: %v", elapsed)
	}
}

func TestScreencopyContextDeadlineIsBounded(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl-context-timeout"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServerMode(sock, 0, 0, 0, mockModeStall, done)
	t.Cleanup(func() {
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, sock)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	img, err := robotgo.CaptureImgNativeContext(ctx)
	if img != nil {
		t.Fatal("stalled context capture returned an image")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("capture error = %v, want context deadline", err)
	}
	if elapsed := time.Since(started); elapsed < 50*time.Millisecond || elapsed > time.Second {
		t.Fatalf("capture did not respect the context deadline: %v", elapsed)
	}
}

func TestScreencopyContextDeadlineBoundsRegistryRoundtrip(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl-registry-timeout"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServerMode(sock, 0, 0, 0, mockModeRegistryStall, done)
	t.Cleanup(func() {
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, sock)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	img, err := robotgo.CaptureImgNativeContext(ctx)
	if img != nil {
		t.Fatal("stalled registry roundtrip returned an image")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("capture error = %v, want context deadline", err)
	}
	if elapsed := time.Since(started); elapsed < 50*time.Millisecond || elapsed > time.Second {
		t.Fatalf("registry roundtrip did not respect the context deadline: %v", elapsed)
	}
}

func TestScreencopyBackendTimeoutPrecedesLongContextDeadline(t *testing.T) {
	dir := t.TempDir()
	sock := "robotgo-wl-backend-timeout"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServerMode(sock, 0, 0, 0, mockModeStall, done)
	t.Cleanup(func() { cleanupMockServer(t, done) })
	waitForMockServer(t, dir, sock)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	img, err := robotgo.CaptureImgNativeContext(ctx)
	if img != nil {
		t.Fatal("stalled backend capture returned an image")
	}
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("backend timeout was reported as caller deadline: err=%v ctx=%v", err, ctx.Err())
	}
	var timeout interface{ Timeout() bool }
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("capture error = %v, want backend timeout", err)
	}
	if elapsed := time.Since(started); elapsed < 1500*time.Millisecond || elapsed > 2500*time.Millisecond {
		t.Fatalf("backend timeout returned outside its safety window: %v", elapsed)
	}
}

func TestScreencopyDmabufFailureDoesNotCloseStdin(t *testing.T) {
	if _, err := unix.FcntlInt(0, unix.F_GETFD, 0); err != nil {
		t.Skipf("stdin is not open in this test environment: %v", err)
	}

	dir := t.TempDir()
	sock := "robotgo-wl-fd"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", sock)
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendDmabuf)
	t.Cleanup(func() { robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto) })

	done := make(chan struct{})
	startMockServerMode(sock, 1, 1, 0, mockModeFailAfterDmabuf, done)
	t.Cleanup(func() {
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, sock)

	bit, err := robotgo.CaptureScreen()
	if bit != nil {
		robotgo.FreeBitmap(bit)
	}
	if err == nil {
		t.Fatal("expected compositor failure")
	}
	if _, err := unix.FcntlInt(0, unix.F_GETFD, 0); err != nil {
		t.Fatalf("capture failure closed stdin: %v", err)
	}
}

func TestScreencopyPersistentClientAndShmPoolReuse(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-wl-persistent"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto)
	})

	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModeMultiCapture, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)

	for i := 0; i < 3; i++ {
		bitmap, err := CaptureScreen()
		if err != nil {
			t.Fatalf("capture #%d failed: %v", i+1, err)
		}
		robotgo.FreeBitmap(bitmap)
	}

	rect := robotgo.GetScreenRect(0)
	if rect.W != 64 || rect.H != 64 {
		t.Fatalf("cached GetScreenRect(0) = %+v, want 64x64", rect)
	}

	if binds := mockManagerBindCount(); binds != 1 {
		t.Fatalf("screencopy manager binds = %d, want 1 (persistent client reuse)", binds)
	}
	if pools, copies := mockBufferRequestCounts(); pools != 1 || copies != 3 {
		t.Fatalf("SHM requests = (pools=%d, copies=%d), want (1, 3)", pools, copies)
	}

	robotgo.CloseWaylandCapture()
	assertNoScreencopyMapping(t)
}

func TestScreencopyAutoBackendPreservesPersistentClientAndShmPool(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-wl-auto-persistent"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto)
	})

	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModeMultiCapture, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)

	for i := 0; i < 3; i++ {
		bitmap, err := CaptureScreen()
		if err != nil {
			t.Fatalf("auto capture #%d failed: %v", i+1, err)
		}
		robotgo.FreeBitmap(bitmap)
	}

	if binds := mockManagerBindCount(); binds != 1 {
		t.Fatalf("WaylandBackendAuto screencopy manager binds = %d, want 1", binds)
	}
	if pools, copies := mockBufferRequestCounts(); pools != 1 || copies != 3 {
		t.Fatalf("WaylandBackendAuto SHM requests = (pools=%d, copies=%d), want (1, 3)", pools, copies)
	}

	robotgo.CloseWaylandCapture()
	assertNoScreencopyMapping(t)
}

func TestScreencopyCaptureOutputRegion(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-wl-region"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	robotgo.SetWaylandBackend(robotgo.WaylandBackendWlShm)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		robotgo.SetWaylandBackend(robotgo.WaylandBackendAuto)
	})

	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModeMultiCapturePixels, done)
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)

	// Strict sub-region capture uses zwlr_screencopy_manager_v1_capture_output_region.
	img, err := robotgo.CaptureImg(1, 1, 2, 2)
	if err != nil {
		t.Fatalf("region CaptureImg(1,1,2,2) failed: %v", err)
	}
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 2 {
		t.Fatalf("region capture bounds = %v, want 2x2", img.Bounds())
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			want := color.RGBA{R: uint8(17 + (y+1)*31), G: uint8(5 + (x+1)*29), B: 73, A: 0xff}
			if got := color.RGBAModel.Convert(img.At(x, y)); got != want {
				t.Fatalf("region pixel (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
	if got := mockRegionCaptureCount(); got != 1 {
		t.Fatalf("capture_output_region calls = %d, want 1", got)
	}

	// Subsequent full-output capture on the same persistent client uses capture_output.
	full, err := robotgo.CaptureImg(0, 0, 4, 4)
	if err != nil {
		t.Fatalf("full CaptureImg(0,0,4,4) failed: %v", err)
	}
	if full.Bounds().Dx() != 4 || full.Bounds().Dy() != 4 {
		t.Fatalf("full capture bounds = %v, want 4x4", full.Bounds())
	}
	if got := mockRegionCaptureCount(); got != 1 {
		t.Fatalf("capture_output_region calls after full capture = %d, want 1", got)
	}
	if binds := mockManagerBindCount(); binds != 1 {
		t.Fatalf("screencopy manager binds = %d, want 1", binds)
	}

	robotgo.CloseWaylandCapture()
	assertNoScreencopyMapping(t)
}

func TestScreencopyCopyWithDamageStream(t *testing.T) {
	dir := t.TempDir()
	const socket = "robotgo-wl-damage-stream"
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", socket)
	t.Setenv("DISPLAY", "")
	t.Setenv("ROBOTGO_DISABLE_PORTAL", "1")
	t.Cleanup(func() {
		robotgo.CloseWaylandCapture()
	})

	done := make(chan struct{})
	startMockServerMode(socket, 0, 0, 0, mockModeDamageStream, done)
	t.Cleanup(func() {
		stopMockServer()
		cleanupMockServer(t, done)
	})
	waitForMockServer(t, dir, socket)

	stream, err := robotgo.OpenWaylandDamageStream(0)
	if err != nil {
		t.Fatalf("OpenWaylandDamageStream(0): %v", err)
	}
	defer func() { _ = stream.Close() }()

	// 1. Initial frame arrives immediately without waiting for damage.
	f1, ok, err := stream.NextFrame(false, time.Second)
	if err != nil || !ok || f1.Image == nil || f1.Image.Bounds().Dx() != 4 || f1.Sequence != 1 {
		t.Fatalf("initial NextFrame = %+v, ok=%v, err=%v", f1, ok, err)
	}

	// 2. Idle output with copy_with_damage stays at 0 FPS (returns timeout ok=false).
	_, ok, err = stream.NextFrame(true, 40*time.Millisecond)
	if err != nil || ok {
		t.Fatalf("idle copy_with_damage = ok=%v, err=%v; want ok=false, nil", ok, err)
	}

	// 3. Emit damage rect (1, 2, 2, 1) with pixel seed 10 -> wakes promptly with damage metadata.
	go func() {
		time.Sleep(25 * time.Millisecond)
		mockEmitDamageFrame(1, 2, 2, 1, 10)
	}()
	f2, ok, err := stream.NextFrame(true, time.Second)
	if err != nil || !ok || f2.Image == nil || f2.Sequence != 2 {
		t.Fatalf("damaged NextFrame = %+v, ok=%v, err=%v", f2, ok, err)
	}
	if f2.FullFrame || f2.Damage.Min.X != 1 || f2.Damage.Min.Y != 2 || f2.Damage.Dx() != 2 || f2.Damage.Dy() != 1 {
		t.Fatalf("damage rect = %v (full=%v), want (1,2)-(3,3) full=false", f2.Damage, f2.FullFrame)
	}
	gotPx := f2.Image.RGBAAt(0, 0)
	wantPx := color.RGBA{R: 17 + 10, G: 5 + 10, B: 73 + 10, A: 0xff}
	if gotPx != wantPx {
		t.Fatalf("damaged frame pixel (0,0) = %v, want %v", gotPx, wantPx)
	}
	if got := mockDamageCopyCount(); got < 2 {
		t.Fatalf("copy_with_damage requests = %d, want >= 2", got)
	}

	// 4. Close() wakes a blocked copy_with_damage call promptly and leaves zero SHM mappings.
	closeDone := make(chan struct{})
	go func() {
		_, _, _ = stream.NextFrame(true, 5*time.Second)
		close(closeDone)
	}()
	time.Sleep(20 * time.Millisecond)
	closeStart := time.Now()
	if err := stream.Close(); err != nil {
		t.Fatalf("stream.Close(): %v", err)
	}
	if elapsed := time.Since(closeStart); elapsed > 200*time.Millisecond {
		t.Fatalf("stream.Close() took %v, want prompt wakeup", elapsed)
	}
	<-closeDone
	assertNoScreencopyMapping(t)
}
