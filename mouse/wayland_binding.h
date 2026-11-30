#pragma once

#include <stdbool.h>
struct wl_display;

/* Accessed only under RobotGo's native mouse lock. */
struct wl_display *rg_wl_connect_endpoint(void);
bool rg_wl_endpoint_matches(bool connected);
void rg_wl_unpin_endpoint(void);

/* Internal link only, not a public C entrypoint. Resolve the real output
 * containing a point and the virtual pointer extents from one layout. */
__attribute__((visibility("hidden"))) int rg_wl_checked_extent(
    struct wl_display *display, int px, int py, int *x, int *y, int *w, int *h);
