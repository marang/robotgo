#ifndef ROBOTGO_SCALE_C_H
#define ROBOTGO_SCALE_C_H

#if defined(IS_LINUX) && !defined(DISPLAY_SERVER_WAYLAND)
#include <ctype.h>
#include <errno.h>
#include <float.h>
#include <locale.h>
#include <math.h>
#include <stdlib.h>

/* X resources use a dot regardless of the embedding application's locale. */
static inline double x11_resource_dpi(XrmValue value, double fallback) {
    if (!value.addr) { return fallback; }
    locale_t numeric = newlocale(LC_NUMERIC_MASK, "C", (locale_t)0);
    if (!numeric) { return fallback; }
    char *end;
    errno = 0;
    double dpi = strtod_l(value.addr, &end, numeric);
    int out_of_range = errno == ERANGE && (dpi >= DBL_MAX || dpi <= DBL_TRUE_MIN);
    while (isspace_l((unsigned char)*end, numeric)) { ++end; }
    freelocale(numeric);
    if ((size_t)(end - value.addr) + 1 != value.size || *end != '\0' ||
        out_of_range || !isfinite(dpi) || !(dpi / 96.0 > 0.0)) {
        return fallback;
    }
    return dpi;
}
#endif

/* Platform declarations are supplied by screen_c.h or the hermetic C harness. */
static inline intptr scaleX();

static inline double sys_scale(int32_t display_id) {
	#if defined(IS_MACOSX)
		CGDirectDisplayID displayID = (CGDirectDisplayID) display_id;
		if (display_id == -1) {
			displayID = CGMainDisplayID();
		}

		CGDisplayModeRef modeRef = CGDisplayCopyDisplayMode(displayID);
		if (modeRef == NULL) {
			return 0.0;
		}
		double pixelWidth = CGDisplayModeGetPixelWidth(modeRef);
		double targetWidth = CGDisplayModeGetWidth(modeRef);
		CGDisplayModeRelease(modeRef);
		if (pixelWidth <= 0.0 || targetWidth <= 0.0) {
			return 0.0;
		}
		return pixelWidth / targetWidth;
	#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
    if (detectDisplayServer() == Wayland) {
        return 1.0; // No global DPI query; assume 1.0 scaling
    }
    Display *dpy = XGetMainDisplay();
    if (!dpy) { return 1.0; }

    int scr = 0; /* Screen number */
    int pixels = DisplayWidth(dpy, scr);
    int mm = DisplayWidthMM(dpy, scr);
    double xres = pixels > 0 && mm > 0 ? pixels * 25.4 / mm : 96.0;

    char *rms = XResourceManagerString(dpy);
    if (rms) {
        XrmDatabase db = XrmGetStringDatabase(rms);
        if (db) {
            XrmValue value;
            char *type = NULL;

            if (XrmGetResource(db, "Xft.dpi", "String", &type, &value)) {
                xres = x11_resource_dpi(value, xres);
            }

            XrmDestroyDatabase(db);
        }
    }
    return xres / 96.0;
#else
    return 1.0;
#endif
	#elif defined(IS_WINDOWS)
		double s = scaleX() / 96.0;
		return s;
	#endif
}

static inline intptr scaleX(){
	#if defined(IS_MACOSX)
		return 0;
	#elif defined(IS_LINUX)
		return 0;
	#elif defined(IS_WINDOWS)
		HDC desktopDc = GetDC(NULL);
		if (desktopDc == NULL) {
			return 0;
		}
		intptr horizontalDPI = GetDeviceCaps(desktopDc, LOGPIXELSX);
		ReleaseDC(NULL, desktopDc);
		return horizontalDPI > 0 ? horizontalDPI : 0;
	#endif
}

#endif /* ROBOTGO_SCALE_C_H */
