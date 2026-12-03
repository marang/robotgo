#pragma once

#include "../base/types.h"
#include "../base/deadbeef_rand.h"
#include "../base/microsleep.h"
#include <math.h>

typedef int (*rg_smooth_emit)(MMPointInt32 previous, MMPointInt32 next, void *context);

static double rg_smooth_norm(double x, double y) {
	/* Reversing the large and small terms can make a normalized axis
	 * velocity exceed two pixels, repeatedly overshooting the target. */
	double big = fmax(fabs(x), fabs(y)), small = fmin(fabs(x), fabs(y));
	return big + 0.4142135623730950488 * small;
}

static void rg_smooth_wait(double low, double high) {
	double delay = low == high ? low : DEADBEEF_UNIFORM(low, high);
	if (delay > 0) { microsleep(delay); }
}

static int rg_smooth_path(MMPointInt32 pos, MMPointInt32 end, double low, double high,
                          rg_smooth_emit emit, void *context) {
	double vx = 0, vy = 0;
	while (pos.x != end.x || pos.y != end.y) {
		double dx = (double)end.x - pos.x, dy = (double)end.y - pos.y;
		double distance = rg_smooth_norm(dx, dy);
		/* Retain the existing final near-target event without an extra sleep. */
		if (distance <= 1.0) { return emit(pos, end, context); }
		double gravity = DEADBEEF_UNIFORM(5.0, 500.0);
		vx += gravity * dx / distance;
		vy += gravity * dy / distance;
		double norm = rg_smooth_norm(vx, vy);
		vx /= norm;
		vy /= norm;
		int sx = (int)floor(vx + 0.5), sy = (int)floor(vy + 0.5);
		/* Never cross, or step away from, either target coordinate. */
		if (sx * dx <= 0) { sx = 0; }
		if (sy * dy <= 0) { sy = 0; }
		if (!sx && !sy) {
			if (fabs(dx) >= fabs(dy)) { sx = dx > 0 ? 1 : -1; }
			else { sy = dy > 0 ? 1 : -1; }
		}
		MMPointInt32 next = MMPointInt32Make(pos.x + sx, pos.y + sy);
		int status = emit(pos, next, context);
		if (status != 0) { return status; }
		pos = next;
		rg_smooth_wait(low, high);
	}
	return 0;
}

/* Unlike an observed absolute path, relative Wayland input has no screen
 * boundary to limit a requested displacement. Bound its number of protocol
 * frames like the Pure-Go backends, even for very large signed deltas. */
static int rg_wayland_smooth_delta(MMPointInt32 end, double low, double high,
                                   rg_smooth_emit emit, void *context) {
	enum { max_steps = 240 };
	MMPointInt32 prev = MMPointZero;
	if (fmax(fabs((double)end.x), fabs((double)end.y)) <= max_steps) {
		return rg_smooth_path(prev, end, low, high, emit, context);
	}
	for (int i = 1; i <= max_steps; i++) {
		double t = (double)i / max_steps;
		double progress = t*t*(3.0 - 2.0*t);
		MMPointInt32 next = MMPointInt32Make((int32_t)round(end.x * progress), (int32_t)round(end.y * progress));
		if (next.x == prev.x && next.y == prev.y) { continue; }
		int status = emit(prev, next, context);
		if (status != 0) { return status; }
		prev = next;
		if (i < max_steps) { rg_smooth_wait(low, high); }
	}
	return 0;
}
