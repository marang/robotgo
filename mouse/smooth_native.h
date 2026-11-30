/* Private to the owning mouse translation unit; checked operations must not
 * select another display or substitute the last injected Wayland position. */
#pragma once
#include "smooth_path.h"

#if defined(IS_MACOSX)
static int rg_quartz_cursor(CGPoint *actual) {
	if (!AXIsProcessTrusted()) { return ROBOTGO_MOUSE_PERMISSION_DENIED; }
	CGEventRef sample = CGEventCreate(NULL);
	if (!sample) { return ROBOTGO_MOUSE_INJECTION_FAILED; }
	CGPoint p = CGEventGetLocation(sample);
	CFRelease(sample);
	if (!isfinite(p.x) || !isfinite(p.y) || p.x < INT32_MIN || p.x > INT32_MAX ||
	    p.y < INT32_MIN || p.y > INT32_MAX) { return ROBOTGO_MOUSE_INVALID; }
	*actual = p;
	return ROBOTGO_MOUSE_OK;
}
#endif

static int rg_smooth_location(MMPointInt32 *pos) {
#if defined(IS_MACOSX)
	CGPoint p;
	int status = rg_quartz_cursor(&p);
	if (status != ROBOTGO_MOUSE_OK) return status;
	*pos = MMPointInt32FromCGPoint(p);
#elif defined(IS_WINDOWS)
	POINT p;
	if (!GetCursorPos(&p)) { return GetLastError() == ERROR_ACCESS_DENIED ?
		ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED; }
	*pos = MMPointInt32FromPOINT(p);
#elif defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND)
	Display *d = XGetMainDisplay();
	if (!d) { return ROBOTGO_MOUSE_NO_DISPLAY; }
	Window root, child;
	int x, y, wx, wy;
	unsigned int state;
	if (!XQueryPointer(d, DefaultRootWindow(d), &root, &child, &x, &y, &wx, &wy, &state)) {
		return ROBOTGO_MOUSE_INJECTION_FAILED;
	}
	*pos = MMPointInt32Make(x, y);
#else
	(void)pos;
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
	return ROBOTGO_MOUSE_OK;
}

static int rg_observe_pointer_endpoint(MMPointInt32 target) {
#if defined(IS_MACOSX)
	/* Do not turn a fractional Quartz mismatch into an apparent hit. */
	CGPoint actual;
	int status = rg_quartz_cursor(&actual);
#else
	MMPointInt32 actual;
	int status = rg_smooth_location(&actual);
#endif
	if (status != ROBOTGO_MOUSE_OK) return status;
	return actual.x == target.x && actual.y == target.y ?
		ROBOTGO_MOUSE_OK : ROBOTGO_MOUSE_INJECTION_FAILED;
}

/* These APIs otherwise clamp out-of-bounds motion but report successful
 * submission. Reject an unreachable native endpoint before moving/holding. */
static int rg_check_smooth_endpoint(MMPointInt32 p) {
#if defined(IS_MACOSX)
	uint32_t count = 0;
	if (CGGetDisplaysWithPoint(CGPointFromMMPointInt32(p), 0, NULL, &count) != kCGErrorSuccess) {
		return ROBOTGO_MOUSE_INJECTION_FAILED;
	}
	return count ? ROBOTGO_MOUSE_OK : ROBOTGO_MOUSE_INVALID;
#elif defined(IS_WINDOWS)
	RECT clip;
	if (!GetClipCursor(&clip)) { return GetLastError() == ERROR_ACCESS_DENIED ?
		ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED; }
	POINT target = {p.x, p.y};
	return p.x >= clip.left && p.x < clip.right && p.y >= clip.top && p.y < clip.bottom &&
		MonitorFromPoint(target, MONITOR_DEFAULTTONULL) != NULL ?
		ROBOTGO_MOUSE_OK : ROBOTGO_MOUSE_INVALID;
#elif defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND)
	Display *d = XGetMainDisplay();
	if (!d) { return ROBOTGO_MOUSE_NO_DISPLAY; }
	Window root;
	int x, y;
	unsigned int width, height, border, depth;
	if (!XGetGeometry(d, DefaultRootWindow(d), &root, &x, &y, &width, &height, &border, &depth)) {
		return ROBOTGO_MOUSE_INJECTION_FAILED;
	}
	return p.x >= 0 && (unsigned int)p.x < width && p.y >= 0 && (unsigned int)p.y < height ?
		ROBOTGO_MOUSE_OK : ROBOTGO_MOUSE_INVALID;
#else
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}

typedef struct {
	bool wayland, relative, drag;
	MMMouseButton button;
} rg_smooth_backend;

static int rg_checked_motion(MMPointInt32 prev, MMPointInt32 next, void *context) {
	rg_smooth_backend *backend = context;
#if defined(IS_MACOSX)
	if (!AXIsProcessTrusted()) { return ROBOTGO_MOUSE_PERMISSION_DENIED; }
	CGEventType type = backend->drag ? MMMouseDragToCGEventType(backend->button) : kCGEventMouseMoved;
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (!source) { return ROBOTGO_MOUSE_INJECTION_FAILED; }
	CGEventRef event = CGEventCreateMouseEvent(source, type, CGPointFromMMPointInt32(next), (CGMouseButton)backend->button);
	CFRelease(source);
	if (!event) { return ROBOTGO_MOUSE_INJECTION_FAILED; }
	MMPointInt32 pos;
	int status = rg_smooth_location(&pos);
	if (status == ROBOTGO_MOUSE_OK) {
		CGEventSetIntegerValueField(event, kCGMouseEventDeltaX, (int64_t)next.x - pos.x);
		CGEventSetIntegerValueField(event, kCGMouseEventDeltaY, (int64_t)next.y - pos.y);
		CGEventPost(kCGHIDEventTap, event);
	}
	CFRelease(event);
	return status;
#elif defined(IS_WINDOWS)
	if (!SetCursorPos(next.x, next.y)) { return GetLastError() == ERROR_ACCESS_DENIED ?
		ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED; }
	return ROBOTGO_MOUSE_OK;
#elif defined(IS_LINUX)
	if (backend->wayland) {
#ifdef ROBOTGO_USE_WAYLAND
		if (!rg_wl_vptr || !rg_wl_display) { return ROBOTGO_MOUSE_NO_DISPLAY; }
		if (!rg_wl_endpoint_matches(true)) return ROBOTGO_MOUSE_NO_DISPLAY;
		if (!backend->relative) {
			int status = rg_wl_queue_checked_point(next);
			if (status != ROBOTGO_MOUSE_OK) return status;
			zwlr_virtual_pointer_v1_frame(rg_wl_vptr);
			status = rg_flush_wayland_mouse();
			if (status == ROBOTGO_MOUSE_OK) { rg_wl_last_x = next.x; rg_wl_last_y = next.y; }
			return status;
		}
		int dx = next.x - prev.x, dy = next.y - prev.y;
		zwlr_virtual_pointer_v1_motion(rg_wl_vptr, 0, wl_fixed_from_int(dx), wl_fixed_from_int(dy));
		zwlr_virtual_pointer_v1_frame(rg_wl_vptr);
		int status = rg_flush_wayland_mouse();
		if (status == ROBOTGO_MOUSE_OK) {
			int64_t x = (int64_t)rg_wl_last_x + dx, y = (int64_t)rg_wl_last_y + dy;
			rg_wl_last_x = x < INT32_MIN ? INT32_MIN : x > INT32_MAX ? INT32_MAX : (int)x;
			rg_wl_last_y = y < INT32_MIN ? INT32_MIN : y > INT32_MAX ? INT32_MAX : (int)y;
		}
		return status;
#else
		return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
	}
#if !defined(DISPLAY_SERVER_WAYLAND)
	Display *d = XGetMainDisplay();
	if (!d) { return ROBOTGO_MOUSE_NO_DISPLAY; }
	if (!XTestFakeMotionEvent(d, DefaultScreen(d), next.x, next.y, CurrentTime)) { return ROBOTGO_MOUSE_INJECTION_FAILED; }
	XSync(d, False);
	return ROBOTGO_MOUSE_OK;
#endif
#endif
	return ROBOTGO_MOUSE_UNSUPPORTED;
}

static int rg_run_smooth(MMPointInt32 start, MMPointInt32 end, double low, double high,
                         rg_smooth_backend backend) {
	if (backend.relative) { return rg_wayland_smooth_delta(end, low, high, rg_checked_motion, &backend); }
	int status = rg_smooth_path(start, end, low, high, rg_checked_motion, &backend);
#if defined(IS_WINDOWS) || (defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND))
	/* SetCursorPos and XTEST may report submission for a clipped point. */
	if (status == ROBOTGO_MOUSE_OK) {
		MMPointInt32 actual;
		status = rg_smooth_location(&actual);
		if (status == ROBOTGO_MOUSE_OK && (actual.x != end.x || actual.y != end.y)) {
			return ROBOTGO_MOUSE_INJECTION_FAILED;
		}
	}
#endif
	return status;
}
