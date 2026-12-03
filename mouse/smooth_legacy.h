#pragma once

/* Preserve the legacy step spacing, waits and best-effort dispatch. Strict
 * operations use the checked interpolation kernel in smooth_path.h instead. */
static double rg_legacy_smooth_norm(double x, double y) {
	double a = fabs(x), b = fabs(y);
	return (1.4142135623730950488016887 - 1.0) * fmax(a, b) + fmin(a, b);
}

bool smoothlyMoveMouse(MMPointInt32 end, double low, double high) {
	MMPointInt32 pos = location();
	double vx = 0, vy = 0, distance;
	while ((distance = rg_legacy_smooth_norm((double)pos.x-end.x, (double)pos.y-end.y)) > 1.0) {
		double gravity = DEADBEEF_UNIFORM(5.0, 500.0);
		vx += gravity * ((double)end.x-pos.x) / distance;
		vy += gravity * ((double)end.y-pos.y) / distance;
		double norm = rg_legacy_smooth_norm(vx, vy);
		vx /= norm;
		vy /= norm;
		pos.x += floor(vx + 0.5);
		pos.y += floor(vy + 0.5);
		moveMouse(pos);
		microsleep(DEADBEEF_UNIFORM(low, high));
	}
	if (pos.x != end.x || pos.y != end.y) { moveMouse(end); }
	return true;
}
