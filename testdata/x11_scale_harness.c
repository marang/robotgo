/* Exercise the production Xrm lookup on synthetic resources, without a server. */
#ifndef _GNU_SOURCE
#define _GNU_SOURCE 1
#endif
#undef NDEBUG
#include <assert.h>
#include <fenv.h>
#include <stdint.h>
#include <stdlib.h>
#include <X11/Xresource.h>

typedef intptr_t intptr;
enum { Wayland = 1 };
static int session, fixture_width_mm = 254;
static char *resources;
static int detectDisplayServer(void) { return session; }
static Display *XGetMainDisplay(void) {
    assert(session != Wayland);
    static char dummy;
    return (Display *)(void *)&dummy;
}
#undef DisplayWidth
#undef DisplayWidthMM
#define DisplayWidth(dpy, scr) ((void)(scr), 1440)
#define DisplayWidthMM(dpy, scr) ((void)(scr), fixture_width_mm)
#define XResourceManagerString(dpy) (resources)
#include "../screen/scale_c.h"

static void check_scales(void) {
    session = 0;
    resources = NULL;
    fixture_width_mm = 254;
    const double physical = sys_scale(-1);
    assert(physical == 1.5);
    char *invalid[] = {"Xft.dpi: NaN", "Xft.dpi: +Inf", "Xft.dpi: -Inf",
        "Xft.dpi: 0", "Xft.dpi: -144", "Xft.dpi: 192oops", "Xft.dpi: 1e999",
        "Xft.dpi: 192,5", "Xft.dpi: garbage", "Xft.dpi:", "Xft.antialias: 1"};
    for (size_t i = 0; i < sizeof(invalid) / sizeof(invalid[0]); ++i) {
        resources = invalid[i];
        assert(sys_scale(-1) == physical);
    }
    fixture_width_mm = 0;
    assert(sys_scale(-1) == 1.0);
    resources = "Xft.dpi: 192.5  ";
    assert(sys_scale(-1) == 192.5 / 96.0);
    session = Wayland;
    assert(sys_scale(-1) == 1.0);
}

int main(void) {
    XrmInitialize();
    check_scales();
    /* Repeat in a comma-decimal locale where the host provides one. */
    if (setlocale(LC_NUMERIC, "de_DE.UTF-8")) {
        check_scales();
    }
#ifdef FE_TOWARDZERO
    if (fesetround(FE_TOWARDZERO) == 0) {
        session = 0;
        fixture_width_mm = 0;
        resources = "Xft.dpi: 1e999";
        assert(sys_scale(-1) == 1.0);
    }
#endif
#ifdef FE_UPWARD
    if (fesetround(FE_UPWARD) == 0) {
        session = 0;
        fixture_width_mm = 0;
        resources = "Xft.dpi: 1e-999";
        assert(sys_scale(-1) == 1.0);
    }
#endif
    return 0;
}
