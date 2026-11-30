/* Included only by the owning mouse translation unit, after mouse_c.h. */
#ifndef ROBOTGO_CHECKED_DRAG_C_H
#define ROBOTGO_CHECKED_DRAG_C_H

enum rg_checked_x11_action { RG_X11_VALIDATE, RG_X11_PRESS, RG_X11_RELEASE, RG_X11_PULSE };

#if defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND)
static int rg_checked_x11_send_button(Display *d, MMMouseButton button, bool down) {
	RobotGoXErrorTrap trap;
	if (!robotgo_xerror_trap_begin(d, &trap)) return ROBOTGO_MOUSE_INJECTION_FAILED;
	int queued = XTestFakeButtonEvent(d, button, down ? True : False, CurrentTime);
	int accepted = robotgo_xerror_trap_end(&trap);
	if (!queued || !accepted) return ROBOTGO_MOUSE_INJECTION_FAILED;
	rg_x11_owned_buttons[button] = down;
	return ROBOTGO_MOUSE_OK;
}
#endif

/* XTEST takes a physical button, while XQueryPointer reports logical masks.
 * New actions require the requested mapping to be observable and unchanged.
 * The existing per-generation ledger is indexed by the physical button. */
static int rg_checked_x11_button(MMMouseButton button, enum rg_checked_x11_action op,
                                 bool at_target, int32_t x, int32_t y, bool *pending) {
	if (pending) *pending = false;
#if defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND)
	Display *d = mainDisplay; /* readiness already bound this connection */
	if (button < 1 || button > 5 || (op == RG_X11_PULSE && button != 4 && button != 5))
		return ROBOTGO_MOUSE_UNSUPPORTED;
	bool down = op != RG_X11_RELEASE;
	bool grab = op != RG_X11_VALIDATE;
	rg_x11_sync_mouse_generation();
	if (!d) return down ? ROBOTGO_MOUSE_NO_DISPLAY : ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
	if (rg_x11_owned_buttons[button] == down) return ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;

	int status = ROBOTGO_MOUSE_OK;
	/* Keep each check and its transition indivisible with respect to other
	 * clients. No Go call, delay or movement runs with the server grabbed. */
	if (grab) XGrabServer(d);
	{
		unsigned char map[256];
		Window root = None, child;
		int rx, ry, wx, wy;
		unsigned int mask;
		int count = XGetPointerMapping(d, map, sizeof(map));
		if (count <= 0)
			status = ROBOTGO_MOUSE_INJECTION_FAILED;
		else if (count < (int)button || map[button - 1] != button)
			status = down ? ROBOTGO_MOUSE_UNSUPPORTED : ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
		else {
			Window wanted = DefaultRootWindow(d);
			Bool observed = XQueryPointer(d, wanted, &root, &child, &rx, &ry, &wx, &wy, &mask);
			/* Release has no coordinate target. The pointer may have crossed
			 * to another screen on this same retained connection. */
			if (!observed && !down && root != None && root != wanted)
				observed = XQueryPointer(d, root, &root, &child, &rx, &ry, &wx, &wy, &mask);
			if (!observed)
				status = ROBOTGO_MOUSE_INJECTION_FAILED;
			else if (((mask & rg_x11_button_mask(button)) != 0) == down)
				status = ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
			else if (down && at_target && (rx != x || ry != y))
				status = ROBOTGO_MOUSE_INJECTION_FAILED;
		}
	}
	/* A button's mapping cannot change until the original press is up.
	 * A changed binding or an observable up ends our ownership; sending an
	 * up now could release somebody else's input. Unknown state is retryable. */
	if (!down && status == ROBOTGO_MOUSE_OWNERSHIP_CONFLICT)
		rg_x11_owned_buttons[button] = false;
	if (op != RG_X11_VALIDATE && status == ROBOTGO_MOUSE_OK) {
		status = rg_checked_x11_send_button(d, button, down);
		if (op == RG_X11_PULSE && status == ROBOTGO_MOUSE_OK) {
			status = rg_checked_x11_send_button(d, button, false);
			if (pending) *pending = status != ROBOTGO_MOUSE_OK;
		}
	}
	if (grab) {
		XUngrabServer(d);
		XFlush(d);
	}
	return status;
#else
	(void)button; (void)op; (void)at_target; (void)x; (void)y;
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}

static int rg_checked_x11_toggle(MMMouseButton button, bool down, bool at, int32_t x, int32_t y) {
	return rg_checked_x11_button(button, down ? RG_X11_PRESS : RG_X11_RELEASE, at, x, y, NULL);
}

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
	return rg_checked_x11_toggle(button, down, false, 0, 0);
#elif defined(IS_WINDOWS)
	POINT current;
	if (down) {
		if (!GetCursorPos(&current)) return GetLastError() == ERROR_ACCESS_DENIED ?
			ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED;
		if (point && (current.x != point->x || current.y != point->y))
			return ROBOTGO_MOUSE_INJECTION_FAILED;
	}
	int key = button == LEFT_BUTTON ? VK_LBUTTON : button == RIGHT_BUTTON ? VK_RBUTTON : VK_MBUTTON;
	if (down && (GetAsyncKeyState(key) & 0x8000)) return ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
	return toggleMouse(down, button);
#elif defined(IS_MACOSX)
	if (!AXIsProcessTrusted()) return ROBOTGO_MOUSE_PERMISSION_DENIED;
	if (down && CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, (CGMouseButton)button))
		return ROBOTGO_MOUSE_OWNERSHIP_CONFLICT;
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
