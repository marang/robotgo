/* Included only by the owning mouse translation unit, after mouse_c.h. */
#ifndef ROBOTGO_CHECKED_DRAG_C_H
#define ROBOTGO_CHECKED_DRAG_C_H
#include "checked_desktop_button.h"

/* Never re-detect the display server while an input transaction owns a
 * button. In particular, release cannot open an X display as a fallback. */
static int rg_checked_pointer_toggle_at(bool wayland, MMMouseButton button, bool down, int click_state, const MMPointInt32 *point) {
	(void)click_state;
	(void)point;
#if defined(IS_LINUX)
	if (wayland) {
#ifdef ROBOTGO_USE_WAYLAND
		uint32_t code; unsigned int index;
		int status = robotgo_wayland_mouse_button_code(button, &code, &index);
		if (status != ROBOTGO_MOUSE_OK) return status;
		if (down && !rg_init_wayland()) return ROBOTGO_MOUSE_NO_DISPLAY;
		if (!rg_wl_vptr || down == rg_wl_owned_buttons[index]) return ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
		if (!rg_wl_release_queued[index]) {
			if (down && point != NULL) {
				/* Reassert the target in the same frame as the press. No
				 * other RobotGo request or sleep can separate the two. */
				status = rg_wl_queue_checked_point(*point);
				if (status != ROBOTGO_MOUSE_OK) return status;
			}
			zwlr_virtual_pointer_v1_button(rg_wl_vptr, 0, code, down ? 1 : 0);
			zwlr_virtual_pointer_v1_frame(rg_wl_vptr);
		}
		status = rg_flush_wayland_mouse();
		if (status == ROBOTGO_MOUSE_OK) {
			rg_wl_owned_buttons[index] = down;
			rg_wl_release_queued[index] = false;
		} else if (status == ROBOTGO_MOUSE_DELIVERY_PENDING) {
			/* A queued transition belongs to THIS virtual pointer. Roll back
			 * a pending press, but retry only the flush of a queued release. */
			rg_wl_owned_buttons[index] = true;
			rg_wl_release_queued[index] = !down;
		}
		return status;
#else
		return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
	}
	return ROBOTGO_MOUSE_UNSUPPORTED;
#elif defined(IS_WINDOWS)
	if (down) {
		int status = rg_desktop_button_available(button, point);
		if (status != ROBOTGO_MOUSE_OK) return status;
	}
	return toggleMouse(down, button);
#elif defined(IS_MACOSX)
	if (down) {
		int status = rg_desktop_button_available(button, point);
		if (status != ROBOTGO_MOUSE_OK) return status;
	} else if (!AXIsProcessTrusted()) return ROBOTGO_MOUSE_PERMISSION_DENIED;
	CGPoint pos;
	if (point) {
		pos = CGPointFromMMPointInt32((*point));
	} else {
		CGEventRef current = CGEventCreate(NULL);
		if (!current) return ROBOTGO_MOUSE_INJECTION_FAILED;
		pos = CGEventGetLocation(current);
		CFRelease(current);
	}
	CGEventRef e = CGEventCreateMouseEvent(NULL, MMMouseToCGEventType(down, button), pos, (CGMouseButton)button);
	if (!e) return ROBOTGO_MOUSE_INJECTION_FAILED;
	if (click_state > 0) CGEventSetIntegerValueField(e, kCGMouseEventClickState, click_state);
	CGEventPost(kCGHIDEventTap, e);
	CFRelease(e);
	return ROBOTGO_MOUSE_OK;
#else
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}

static int robotgo_checked_pointer_toggle(bool wayland, MMMouseButton button, bool down, int click_state) {
	return rg_checked_pointer_toggle_at(wayland, button, down, click_state, NULL);
}
static int rg_checked_click_toggle_at(bool wayland, MMMouseButton button, bool down,
                                      int click_state, int32_t x, int32_t y) {
	MMPointInt32 point = MMPointInt32Make(x, y);
	return rg_checked_pointer_toggle_at(wayland, button, down, click_state, &point);
}

/* rg_init_wayland() has opened the leased virtual pointer. Bounds may change
 * after preflight; the movement primitive also rechecks before posting. */
static int robotgo_checked_wayland_drag_target(int32_t x, int32_t y) {
#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
	uint32_t sx, sy;
	return rg_wl_checked_coordinates(MMPointInt32Make(x, y), &sx, &sy);
#else
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}
#endif
