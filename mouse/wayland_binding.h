#pragma once

#include <stdbool.h>
struct wl_display;

/* Accessed only under RobotGo's native mouse lock. */
#define RG_WL_INTERNAL __attribute__((visibility("hidden")))
RG_WL_INTERNAL struct wl_display *rg_wl_connect_endpoint(void);
RG_WL_INTERNAL bool rg_wl_endpoint_matches(bool connected);
RG_WL_INTERNAL void rg_wl_unpin_endpoint(void);

/* Internal link only, not a public C entrypoint. Resolve the real output
 * containing a point and the virtual pointer extents from one layout. */
RG_WL_INTERNAL int rg_wl_checked_extent(
    struct wl_display *display, int px, int py, int *x, int *y, int *w, int *h);
