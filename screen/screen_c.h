//#include "../base/os.h"

#if defined(IS_MACOSX)
	#include <ApplicationServices/ApplicationServices.h>
#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
    #include <X11/Xlib.h>
    #include <X11/Xresource.h>
#endif
    #include "../base/os.h"
    #if defined(ROBOTGO_USE_WAYLAND)
        #include <wayland-client.h>
        #include "../window/get_bounds_wayland.h"
    #endif
    // #include "../base/xdisplay_c.h"
#endif

#if defined(IS_LINUX) && defined(ROBOTGO_USE_WAYLAND)
static inline int wayland_screen_rect(int32_t display_id, int32_t *x,
                                      int32_t *y, int32_t *w, int32_t *h) {
    if (robotgo_wayland_cached_screen_rect(display_id, x, y, w, h) == 0) {
        return 0;
    }

    struct wl_display *display = wl_display_connect(NULL);
    if (!display) {
        return -1;
    }

    int xx = 0;
    int yy = 0;
    int ww = 0;
    int hh = 0;
    int rc = get_screen_rect_wayland(display, display_id,
                                     &xx, &yy, &ww, &hh);
    wl_display_disconnect(display);
    if (rc != 0 || ww <= 0 || hh <= 0) {
        return -1;
    }

    if (x) {
        *x = (int32_t)xx;
    }
    if (y) {
        *y = (int32_t)yy;
    }
    if (w) {
        *w = (int32_t)ww;
    }
    if (h) {
        *h = (int32_t)hh;
    }
    return 0;
}

static inline int wayland_main_bounds(int32_t *w, int32_t *h) {
    // Output index 0 is the deterministic primary; -1 is the aggregate desktop.
    return wayland_screen_rect(0, NULL, NULL, w, h);
}
#endif

#include "scale_c.h"

static inline MMSizeInt32 getMainDisplaySize(void) {
#if defined(IS_MACOSX)
	CGDirectDisplayID displayID = CGMainDisplayID();
	CGRect displayRect = CGDisplayBounds(displayID);
	
	CGSize size = displayRect.size;
	return MMSizeInt32Make((int32_t)size.width, (int32_t)size.height);
#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
    // debug: log which display server branch we take
    if (detectDisplayServer() == Wayland) {
        int32_t w = 0;
        int32_t h = 0;
#if defined(ROBOTGO_USE_WAYLAND)
        if (wayland_main_bounds(&w, &h) == 0) {
            return MMSizeInt32Make(w, h);
        }
#endif
        return MMSizeInt32Make(0, 0);
    }
    Display *display = XGetMainDisplay();
    if (!display) { return MMSizeInt32Make(0, 0); }
    const int screen = DefaultScreen(display);

    return MMSizeInt32Make(
                            (int32_t)DisplayWidth(display, screen),
                            (int32_t)DisplayHeight(display, screen));
#else
    int32_t w = 0;
    int32_t h = 0;
#if defined(ROBOTGO_USE_WAYLAND)
    if (wayland_main_bounds(&w, &h) == 0) {
        return MMSizeInt32Make(w, h);
    }
#endif
    return MMSizeInt32Make(0, 0);
#endif
#elif defined(IS_WINDOWS)
	return MMSizeInt32Make(
 						(int32_t)GetSystemMetrics(SM_CXSCREEN),
 		                (int32_t)GetSystemMetrics(SM_CYSCREEN));
#endif
}

static inline MMRectInt32 getScreenRect(int32_t display_id) {
#if defined(IS_MACOSX)
	CGDirectDisplayID displayID = (CGDirectDisplayID) display_id;
	if (display_id == -1) {
		displayID = CGMainDisplayID();
	}
	CGRect displayRect = CGDisplayBounds(displayID);

	CGPoint point = displayRect.origin;
	CGSize size = displayRect.size;
	return MMRectInt32Make(
		(int32_t)point.x, (int32_t)point.y,
		(int32_t)size.width, (int32_t)size.height);
#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
    if (detectDisplayServer() == Wayland) {
        int32_t w = 0;
        int32_t h = 0;
#if defined(ROBOTGO_USE_WAYLAND)
        if (wayland_main_bounds(&w, &h) == 0) {
            return MMRectInt32Make(0, 0, w, h);
        }
#endif
        return MMRectInt32Make(0, 0, 0, 0);
    }
    Display *display = XGetMainDisplay();
    if (!display) { return MMRectInt32Make(0, 0, 0, 0); }
    const int screen = DefaultScreen(display);

    return MMRectInt32Make(
                    (int32_t)0, (int32_t)0,
                    (int32_t)DisplayWidth(display, screen),
                    (int32_t)DisplayHeight(display, screen));
#else
    int32_t x = 0;
    int32_t y = 0;
    int32_t w = 0;
    int32_t h = 0;
#if defined(ROBOTGO_USE_WAYLAND)
    if (wayland_screen_rect(display_id, &x, &y, &w, &h) == 0) {
        return MMRectInt32Make(x, y, w, h);
    }
#endif
    return MMRectInt32Make(0, 0, 0, 0);
#endif
#elif defined(IS_WINDOWS)
	if (GetSystemMetrics(SM_CMONITORS) == 1 
			|| display_id == -1 || display_id == 0) {
 		return MMRectInt32Make(
						(int32_t)0,
						(int32_t)0,
			 			(int32_t)GetSystemMetrics(SM_CXSCREEN),
 		                (int32_t)GetSystemMetrics(SM_CYSCREEN));
 	} else {
 		return MMRectInt32Make(
			 			(int32_t)GetSystemMetrics(SM_XVIRTUALSCREEN),
						(int32_t)GetSystemMetrics(SM_YVIRTUALSCREEN),
						(int32_t)GetSystemMetrics(SM_CXVIRTUALSCREEN),
 		                (int32_t)GetSystemMetrics(SM_CYVIRTUALSCREEN));
 	}
#endif
}

static inline bool pointVisibleOnMainDisplay(MMPointInt32 point){
	MMSizeInt32 displaySize = getMainDisplaySize();
	return point.x < displaySize.w && point.y < displaySize.h;
}
