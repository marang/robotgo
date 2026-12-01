/* Private to the native mouse translation unit, after mouse_c.h. */
#ifndef ROBOTGO_SCROLL_CHECKED_C_H
#define ROBOTGO_SCROLL_CHECKED_C_H

#include <stdint.h>

#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
enum { RG_SCROLL_MAX_STEPS = 1000 };

static int rg_checked_wayland_scroll_axis(uint32_t axis, int32_t steps, bool *submitted) {
	const int32_t direction = steps > 0 ? -1 : 1; /* positive input = left/up */
	const wl_fixed_t value = wl_fixed_from_int(15 * direction);
	for (int32_t i = 0; i < (steps < 0 ? -steps : steps); ++i) {
		*submitted = true; /* queued requests cannot safely be replayed */
		zwlr_virtual_pointer_v1_axis_source(rg_wl_vptr, WL_POINTER_AXIS_SOURCE_WHEEL);
		/* axis_discrete carries both the continuous value and wheel detent. */
		zwlr_virtual_pointer_v1_axis_discrete(rg_wl_vptr, 0, axis, value, direction);
		zwlr_virtual_pointer_v1_frame(rg_wl_vptr);
		int status = rg_flush_wayland_mouse();
		if (status != ROBOTGO_MOUSE_OK) return status;
	}
	return ROBOTGO_MOUSE_OK;
}
#endif

static int rg_checked_scroll(bool wayland, int32_t x, int32_t y, bool *submitted) {
	*submitted = false;
#if defined(IS_LINUX)
	if (!wayland) return ROBOTGO_MOUSE_UNSUPPORTED; /* XTEST uses button pairs. */
#else
	(void)wayland;
#endif
	if (x == 0 && y == 0) return ROBOTGO_MOUSE_OK;
#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
	if (x < -RG_SCROLL_MAX_STEPS || x > RG_SCROLL_MAX_STEPS ||
	    y < -RG_SCROLL_MAX_STEPS || y > RG_SCROLL_MAX_STEPS) return ROBOTGO_MOUSE_INVALID;
	if (!rg_init_wayland() || !rg_wl_vptr) return ROBOTGO_MOUSE_NO_DISPLAY;
	int status = rg_checked_wayland_scroll_axis(WL_POINTER_AXIS_VERTICAL_SCROLL, y, submitted);
	if (status != ROBOTGO_MOUSE_OK) return status;
	return rg_checked_wayland_scroll_axis(WL_POINTER_AXIS_HORIZONTAL_SCROLL, x, submitted);
#elif defined(IS_WINDOWS)
	const int32_t limit = INT32_MAX / WHEEL_DELTA;
	if (x < -limit || x > limit || y < -limit || y > limit) return ROBOTGO_MOUSE_INVALID;
	INPUT inputs[2] = {0};
	UINT count = 0;
	if (x != 0) {
		inputs[count].type = INPUT_MOUSE;
		inputs[count].mi.dwFlags = MOUSEEVENTF_HWHEEL;
		inputs[count++].mi.mouseData = (DWORD)(-x * WHEEL_DELTA);
	}
	if (y != 0) {
		inputs[count].type = INPUT_MOUSE;
		inputs[count].mi.dwFlags = MOUSEEVENTF_WHEEL;
		inputs[count++].mi.mouseData = (DWORD)(y * WHEEL_DELTA);
	}
	SetLastError(ERROR_SUCCESS);
	UINT sent = SendInput(count, inputs, sizeof(INPUT));
	*submitted = sent != 0;
	if (sent == count) return ROBOTGO_MOUSE_OK;
	return sent == 0 && GetLastError() == ERROR_ACCESS_DENIED ?
		ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED;
#elif defined(IS_MACOSX)
	if (!AXIsProcessTrusted()) return ROBOTGO_MOUSE_PERMISSION_DENIED;
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (!source) return ROBOTGO_MOUSE_INJECTION_FAILED;
	CGEventRef event = CGEventCreateScrollWheelEvent(source, kCGScrollEventUnitPixel, 2, y, x);
	if (event) {
		CGEventPost(kCGHIDEventTap, event); /* Quartz does not acknowledge delivery. */
		*submitted = true;
		CFRelease(event);
	}
	CFRelease(source);
	return *submitted ? ROBOTGO_MOUSE_OK : ROBOTGO_MOUSE_INJECTION_FAILED;
#else
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}
#endif
