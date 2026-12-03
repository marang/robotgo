/* Included only by the owning mouse translation unit, after mouse_c.h. */
#ifndef ROBOTGO_CHECKED_DRAG_C_H
#define ROBOTGO_CHECKED_DRAG_C_H

/* Never re-detect the display server while an input transaction owns a
 * button. In particular, release cannot open an X display as a fallback. */
static int rg_checked_pointer_toggle_at(bool wayland, MMMouseButton button, bool down, const MMPointInt32 *point) {
#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
	if (wayland) {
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
	}
#else
	(void)wayland; (void)button; (void)down; (void)point;
#endif
	return ROBOTGO_MOUSE_UNSUPPORTED;
}

/* rg_init_wayland() has opened the leased virtual pointer. Bounds may change
 * after preflight; the movement primitive also rechecks before posting. */
static int rg_checked_wayland_move(MMPointInt32 point) {
#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
	rg_smooth_backend backend = { .wayland = true };
	return rg_checked_motion(point, point, &backend);
#else
	(void)point;
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}

static int robotgo_checked_wayland_drag_target(int32_t x, int32_t y) {
#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
	uint32_t sx, sy;
	return rg_wl_checked_coordinates(MMPointInt32Make(x, y), &sx, &sy);
#else
	(void)x; (void)y;
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}
#endif
