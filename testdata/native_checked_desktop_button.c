/* No native functions are available here. The checked button helper must
 * refuse both sides of any shared desktop transition without dispatch. */
#undef NDEBUG
#include <assert.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
typedef unsigned int MMMouseButton;
typedef struct { int32_t x, y; } MMPointInt32;
enum { ROBOTGO_MOUSE_UNSUPPORTED = 2 };

#include "../mouse/checked_drag_c.h"

int main(void) {
	MMPointInt32 target = {10, 20};
	assert(rg_checked_wayland_move(target) == ROBOTGO_MOUSE_UNSUPPORTED);
	for (int selector = 0; selector <= 1; ++selector) {
		for (int down = 0; down <= 1; ++down) {
			assert(rg_checked_pointer_toggle_at(selector, 1, down, NULL) == ROBOTGO_MOUSE_UNSUPPORTED);
			assert(rg_checked_pointer_toggle_at(selector, 1, down, &target) == ROBOTGO_MOUSE_UNSUPPORTED);
		}
	}
	assert(robotgo_checked_wayland_drag_target(0, 0) == ROBOTGO_MOUSE_UNSUPPORTED);
	return 0;
}
