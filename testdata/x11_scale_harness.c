/* Exercise the production Xrm lookup on synthetic resources, without a server. */
#undef NDEBUG
#include <assert.h>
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

int main(void) {
    XrmInitialize();
    const double physical = sys_scale(-1);
    assert(physical == 1.5);
    char *invalid[] = {"Xft.dpi: NaN", "Xft.dpi: +Inf", "Xft.dpi: -Inf",
        "Xft.dpi: 0", "Xft.dpi: -144", "Xft.dpi: 192oops", "Xft.dpi: 1e999",
        "Xft.dpi: garbage", "Xft.dpi:", "Xft.antialias: 1"};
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
    return 0;
}
