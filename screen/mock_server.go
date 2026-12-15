//go:build cgo && linux && wayland && test
// +build cgo,linux,wayland,test

package screen

/*
#cgo pkg-config: wayland-server
#include "testdata/mock_server.c"
*/
import "C"
import "unsafe"

const (
	mockModePointerGap         = uint32(C.MOCK_MODE_POINTER_GAP)
	mockModeMultiCapture       = uint32(C.MOCK_MODE_MULTI_CAPTURE)
	mockModeMultiCapturePixels = uint32(C.MOCK_MODE_MULTI_CAPTURE_PIXELS)
	mockModeDamageStream       = uint32(C.MOCK_MODE_DAMAGE_STREAM)
)

func startMockServer(socket string, maj, min uint32, modifier uint64, done chan struct{}) {
	startMockServerMode(socket, maj, min, modifier, 0, done)
}

func startMockServerMode(socket string, maj, min uint32, modifier uint64, mode uint32, done chan struct{}) {
	csock := C.CString(socket)
	go func() {
		C.run_mock_server_mode(csock, C.uint32_t(maj), C.uint32_t(min), C.uint64_t(modifier), C.uint32_t(mode))
		C.free(unsafe.Pointer(csock))
		close(done)
	}()
}

func stopMockServer() {
	C.stop_mock_server()
}

func startMockServerBufferMetadata(socket string, width, height, stride uint32, dmabuf bool, done chan struct{}) {
	csock := C.CString(socket)
	mode := C.uint32_t(C.MOCK_MODE_BUFFER_METADATA)
	if dmabuf {
		mode = C.MOCK_MODE_DMABUF_METADATA
	}
	go func() {
		C.run_mock_server_buffer_metadata(csock, 0, 0, 0, mode, C.uint32_t(width), C.uint32_t(height), C.uint32_t(stride))
		C.free(unsafe.Pointer(csock))
		close(done)
	}()
}

func mockBufferRequestCounts() (pools, copies uint32) {
	return uint32(C.mock_pool_request_count()), uint32(C.mock_copy_request_count())
}

func mockManagerBindCount() uint32   { return uint32(C.mock_manager_bind_count()) }
func mockRegionCaptureCount() uint32 { return uint32(C.mock_region_capture_count()) }
func mockDamageCopyCount() uint32    { return uint32(C.mock_damage_copy_request_count()) }

func mockEmitDamageFrame(x, y, w, h, seed uint32) {
	C.mock_emit_damage_frame(C.uint32_t(x), C.uint32_t(y), C.uint32_t(w), C.uint32_t(h), C.uint32_t(seed))
}

func mockPointerFrameCount() uint32 { return uint32(C.mock_pointer_frame_count()) }

func mockDragState() (uint32, uint32, uint32, uint32, uint32) {
	var down, up, x, y C.uint32_t
	sequence := C.mock_drag_state(&down, &up, &x, &y)
	return uint32(sequence), uint32(down), uint32(up), uint32(x), uint32(y)
}

func mockPointerMotion() (int32, int32) {
	return int32(C.mock_pointer_motion_delta(0)), int32(C.mock_pointer_motion_delta(1))
}

func mockPointerScroll(axis uint32) (sourceCount, source uint32, value, discreteValue, discrete int32) {
	return uint32(C.mock_pointer_axis_source_count()), uint32(C.mock_pointer_axis_source()),
		int32(C.mock_pointer_axis_value(C.uint32_t(axis))),
		int32(C.mock_pointer_axis_discrete_value(C.uint32_t(axis))),
		int32(C.mock_pointer_axis_discrete_count(C.uint32_t(axis)))
}
