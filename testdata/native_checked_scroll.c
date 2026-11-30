/* Build per platform with synthetic OS entry points; no display libraries. */
#undef NDEBUG
#include <assert.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

enum { ROBOTGO_MOUSE_OK, ROBOTGO_MOUSE_NO_DISPLAY, ROBOTGO_MOUSE_UNSUPPORTED,
       ROBOTGO_MOUSE_INJECTION_FAILED, ROBOTGO_MOUSE_OWNERSHIP_CONFLICT,
       ROBOTGO_MOUSE_INVALID, ROBOTGO_MOUSE_DELIVERY_PENDING, ROBOTGO_MOUSE_PERMISSION_DENIED };

#ifdef IS_WINDOWS
typedef uint32_t DWORD, UINT;
typedef struct { UINT type; struct { DWORD dwFlags, mouseData; } mi; } INPUT;
enum { INPUT_MOUSE, WHEEL_DELTA=120, MOUSEEVENTF_HWHEEL=4096, MOUSEEVENTF_WHEEL=2048,
       ERROR_SUCCESS=0, ERROR_ACCESS_DENIED=5 };
static UINT sent, calls, want_count = 2;
static DWORD only_axis;
static int32_t only_delta;
static DWORD last_error;
static void SetLastError(DWORD n) { last_error = n; }
static DWORD GetLastError(void) { return last_error; }
static UINT SendInput(UINT n, INPUT *in, int size) {
	++calls;
	assert(n == want_count && size == sizeof(INPUT));
	if (n == 1) {
		assert(in[0].type == INPUT_MOUSE && in[0].mi.dwFlags == only_axis && (int32_t)in[0].mi.mouseData == only_delta);
	} else {
		assert(in[0].type == INPUT_MOUSE && in[0].mi.dwFlags == MOUSEEVENTF_HWHEEL && (int32_t)in[0].mi.mouseData == -240);
		assert(in[1].type == INPUT_MOUSE && in[1].mi.dwFlags == MOUSEEVENTF_WHEEL && (int32_t)in[1].mi.mouseData == -360);
	}
	last_error = ERROR_ACCESS_DENIED; /* only authoritative on zero insertion */
	return sent;
}
#elif defined(IS_MACOSX)
typedef void *CGEventSourceRef, *CGEventRef;
enum { kCGEventSourceStateHIDSystemState, kCGScrollEventUnitPixel, kCGHIDEventTap };
static int source, event, probes, source_allocs, event_allocs, source_releases, event_releases, posts;
static bool trusted, have_source, have_event;
static bool AXIsProcessTrusted(void) { ++probes; return trusted; }
static CGEventSourceRef CGEventSourceCreate(int state) {
	assert(state == kCGEventSourceStateHIDSystemState); ++source_allocs; return have_source ? &source : NULL;
}
static CGEventRef CGEventCreateScrollWheelEvent(CGEventSourceRef s, int unit, int count, int32_t dy, int32_t dx) {
	assert(s == &source && unit == kCGScrollEventUnitPixel && count == 2 && dy == -3 && dx == 2);
	++event_allocs; return have_event ? &event : NULL;
}
static void CGEventPost(int tap, CGEventRef e) { assert(tap == kCGHIDEventTap && e == &event); ++posts; }
static void CFRelease(void *object) {
	if (object == &source) ++source_releases; else { assert(object == &event); ++event_releases; }
}
#elif defined(IS_X11)
typedef int MMMouseButton;
enum { RG_X11_PULSE };
static int pulses, fail_at, wanted_button = 4;
static bool fail_release;
static int rg_checked_x11_button(int button, int op, bool at, int32_t x, int32_t y, bool *pending) {
	assert(button == wanted_button && op == RG_X11_PULSE && !at && !x && !y);
	*pending = ++pulses == fail_at && fail_release;
	return pulses == fail_at ? ROBOTGO_MOUSE_INJECTION_FAILED : ROBOTGO_MOUSE_OK;
}
#elif defined(IS_LINUX)
#define ROBOTGO_USE_WAYLAND
#define DISPLAY_SERVER_WAYLAND /* no X11 symbol is available */
typedef int32_t wl_fixed_t;
enum { WL_POINTER_AXIS_SOURCE_WHEEL, WL_POINTER_AXIS_VERTICAL_SCROLL = 0, WL_POINTER_AXIS_HORIZONTAL_SCROLL = 1 };
static void *rg_wl_vptr;
static int vptr, frames, flushes, fail_at, vertical, horizontal;
static bool rg_init_wayland(void) { return rg_wl_vptr != NULL; }
static wl_fixed_t wl_fixed_from_int(int n) { return n * 256; }
static void zwlr_virtual_pointer_v1_axis_source(void *p, int source) { assert(p == &vptr && source == WL_POINTER_AXIS_SOURCE_WHEEL); }
static void zwlr_virtual_pointer_v1_axis_discrete(void *p, uint32_t t, uint32_t axis, wl_fixed_t value, int32_t steps) {
	assert(p == &vptr && t == 0);
	if (axis == WL_POINTER_AXIS_VERTICAL_SCROLL) { assert(value == 3840 && steps == 1); ++vertical; }
	else { assert(axis == WL_POINTER_AXIS_HORIZONTAL_SCROLL && value == -3840 && steps == -1); ++horizontal; }
}
static void zwlr_virtual_pointer_v1_frame(void *p) { assert(p == &vptr); ++frames; }
static int rg_flush_wayland_mouse(void) { return ++flushes == fail_at ? ROBOTGO_MOUSE_DELIVERY_PENDING : ROBOTGO_MOUSE_OK; }
#endif

#include "../mouse/scroll_checked_c.h"

int main(void) {
	bool submitted = true;
	assert(rg_checked_scroll(true, 0, 0, &submitted) == ROBOTGO_MOUSE_OK && !submitted);
#ifdef IS_WINDOWS
	assert(rg_checked_scroll(false, 1, INT32_MIN, &submitted) == ROBOTGO_MOUSE_INVALID && !submitted);
	assert(rg_checked_scroll(false, INT32_MAX, -1, &submitted) == ROBOTGO_MOUSE_INVALID && !submitted && calls == 0);
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_PERMISSION_DENIED && !submitted);
	sent = 1;
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_INJECTION_FAILED && submitted);
	sent = 2;
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_OK && submitted && calls == 3);
	want_count = sent = 1;
	only_axis = MOUSEEVENTF_HWHEEL; only_delta = 120;
	assert(rg_checked_scroll(false, -1, 0, &submitted) == ROBOTGO_MOUSE_OK && submitted);
	only_axis = MOUSEEVENTF_WHEEL; only_delta = 240;
	assert(rg_checked_scroll(false, 0, 2, &submitted) == ROBOTGO_MOUSE_OK && submitted && calls == 5);
#elif defined(IS_MACOSX)
	assert(probes == 0);
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_PERMISSION_DENIED && !submitted && source_allocs == 0);
	trusted = true;
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_INJECTION_FAILED && !submitted && event_allocs == 0);
	have_source = true;
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_INJECTION_FAILED && !submitted && source_releases == 1 && posts == 0);
	have_event = true;
	assert(rg_checked_scroll(false, 2, -3, &submitted) == ROBOTGO_MOUSE_OK && submitted);
	assert(posts == 1 && event_releases == 1 && source_releases == 2);
#elif defined(IS_X11)
	assert(rg_checked_scroll(false, 1, 1, &submitted) == ROBOTGO_MOUSE_UNSUPPORTED && !submitted && !pulses);
	fail_at = 1;
	assert(rg_checked_scroll(false, 0, 3, &submitted) == ROBOTGO_MOUSE_INJECTION_FAILED && !submitted && pulses == 1);
	pulses = 0; fail_at = 2;
	assert(rg_checked_scroll(false, 0, 3, &submitted) == ROBOTGO_MOUSE_INJECTION_FAILED && submitted && pulses == 2);
	pulses = 0; fail_at = 1; fail_release = true; wanted_button = 5;
	assert(rg_checked_scroll(false, 0, -2, &submitted) == ROBOTGO_MOUSE_DELIVERY_PENDING && submitted && pulses == 1);
#elif defined(IS_LINUX)
	assert(rg_checked_scroll(true, 1, -1, &submitted) == ROBOTGO_MOUSE_NO_DISPLAY && !submitted);
	rg_wl_vptr = &vptr;
	assert(rg_checked_scroll(true, 1001, -1, &submitted) == ROBOTGO_MOUSE_INVALID && !submitted);
	assert(rg_checked_scroll(true, 1, INT32_MIN, &submitted) == ROBOTGO_MOUSE_INVALID && !submitted && frames == 0);
	fail_at = 2;
	assert(rg_checked_scroll(true, 2, -3, &submitted) == ROBOTGO_MOUSE_DELIVERY_PENDING && submitted);
	assert(frames == 2 && flushes == 2 && vertical == 2 && horizontal == 0); /* stop before the other axis */
	assert(rg_checked_scroll(true, 2, -3, &submitted) == ROBOTGO_MOUSE_OK && submitted && frames == 7 && flushes == 7);
	assert(vertical == 5 && horizontal == 2);
#endif
	return 0;
}
