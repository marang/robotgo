#include "../mouse/smooth_path.h"
#include <stdio.h>

uint32_t deadbeef_rand(void) { return 177; }

static int legacy_moves, legacy_waits, observed[4];
static MMPointInt32 location(void) { return MMPointInt32Make(0, 0); }
static void moveMouse(MMPointInt32 p) {
	if (legacy_moves < 4) observed[legacy_moves] = p.x;
	legacy_moves++;
	/* The synthetic device never moves. This is the old void dispatch,
	 * including the case where a backend dropped an intermediate event. */
}
static void record_wait(double delay) { (void)delay; legacy_waits++; }
#define microsleep record_wait
#include "../mouse/smooth_legacy.h"
#undef microsleep

struct fixture { MMPointInt32 goal, last; int steps, fail; };

static int record(MMPointInt32 prev, MMPointInt32 next, void *context) {
	struct fixture *f = context;
	f->steps++;
	if (f->steps == f->fail) { return 37; }
	int64_t dx = (int64_t)next.x - prev.x, dy = (int64_t)next.y - prev.y;
	if (prev.x != f->last.x || prev.y != f->last.y ||
	    llabs(dx) > 1 || llabs(dy) > 1 || (dx == 0 && dy == 0) ||
	    dx * ((int64_t)f->goal.x - prev.x) < 0 || dy * ((int64_t)f->goal.y - prev.y) < 0 ||
	    (prev.x == f->goal.x && dx) || (prev.y == f->goal.y && dy)) { return 91; }
	f->last = next;
	return 0;
}

int main(void) {
	if (!smoothlyMoveMouse(MMPointInt32Make(7, 0), 1.0, 3.0) ||
	    legacy_moves != 4 || legacy_waits != 3 || observed[0] != 2 ||
	    observed[1] != 4 || observed[2] != 6 || observed[3] != 7) { return 3; }
	int32_t starts[] = {0, INT32_MAX-64, INT32_MIN+64};
	for (unsigned i = 0; i < sizeof(starts)/sizeof(starts[0]); i++) {
		MMPointInt32 start = MMPointInt32Make(starts[i], starts[i]);
		for (int dx = -51; dx <= 51; dx += 1) {
			for (int dy = -7; dy <= 7; dy++) {
				struct fixture f = {MMPointInt32Make(start.x+dx, start.y+dy), start, 0, -1};
				if (rg_smooth_path(start, f.goal, 0, 0, record, &f) != 0 ||
				    f.last.x != f.goal.x || f.last.y != f.goal.y ||
				    f.steps > abs(dx)+abs(dy)) { return 1; }
			}
		}
	}
	MMPointInt32 start = MMPointInt32Make(0,0);
	for (int at = 1; at <= 3; at++) {
		struct fixture f = {MMPointInt32Make(3,0), start, 0, at};
		if (rg_smooth_path(start, f.goal, 0, 0, record, &f) != 37 || f.steps != at) { return 2; }
	}
	return 0;
}
