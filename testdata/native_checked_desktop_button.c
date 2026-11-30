/* No OS headers, input injection, UI, or desktop connection. Compile both
 * real admission paths against independently controlled native observations. */
#include <assert.h>
#include <stdbool.h>
#include <stddef.h>
typedef struct { int x,y; } MMPointInt32;
typedef int MMMouseButton;
enum { ROBOTGO_MOUSE_OK, ROBOTGO_MOUSE_INJECTION_FAILED,
	ROBOTGO_MOUSE_OWNERSHIP_CONFLICT, ROBOTGO_MOUSE_PERMISSION_DENIED };
static bool readable, held;
static int watched, probes, native_error;
#if defined(IS_WINDOWS)
enum { LEFT_BUTTON=1, CENTER_BUTTON=2, RIGHT_BUTTON=3,
	VK_LBUTTON=1, VK_RBUTTON=2, VK_MBUTTON=4, ERROR_ACCESS_DENIED=5 };
typedef struct { long x,y; } POINT;
static int GetCursorPos(POINT *p) { *p=(POINT){-5,8}; return readable; }
static int GetLastError(void) { return native_error; }
static short GetAsyncKeyState(int key) {
	++probes;
	return watched==key && held ? (short)0x8000 : 1; /* Low bit is not a hold. */
}
#elif defined(IS_MACOSX)
enum { LEFT_BUTTON=0, RIGHT_BUTTON=1, CENTER_BUTTON=2, kCGEventSourceStateCombinedSessionState=0 };
typedef int CGMouseButton;
static bool AXIsProcessTrusted(void) { return readable; }
static bool CGEventSourceButtonState(int source, CGMouseButton button) {
	assert(source==kCGEventSourceStateCombinedSessionState);
	++probes;
	return watched==button && held;
}
#endif
#include "../mouse/checked_desktop_button.h"
int main(void) {
	const MMMouseButton buttons[] = { LEFT_BUTTON, CENTER_BUTTON, RIGHT_BUTTON };
#if defined(IS_WINDOWS)
	const int native[] = { VK_LBUTTON, VK_MBUTTON, VK_RBUTTON };
	native_error=ERROR_ACCESS_DENIED;
#else
	const int *native=buttons;
	(void)native_error;
#endif
	assert(rg_desktop_button_available(RIGHT_BUTTON,NULL)==ROBOTGO_MOUSE_PERMISSION_DENIED && probes==0);
	readable=true;
	for (int i=0;i<3;i++) {
		watched=native[i]; held=true;
		assert(rg_desktop_button_available(buttons[i],NULL)==ROBOTGO_MOUSE_OWNERSHIP_CONFLICT);
		assert(rg_desktop_button_available(buttons[(i+1)%3],NULL)==ROBOTGO_MOUSE_OK);
		held=false;
		assert(rg_desktop_button_available(buttons[i],NULL)==ROBOTGO_MOUSE_OK);
	}
#if defined(IS_WINDOWS)
	MMPointInt32 moved={-4,8}, unchanged={-5,8};
	assert(rg_desktop_button_available(LEFT_BUTTON,&moved)==ROBOTGO_MOUSE_INJECTION_FAILED);
	assert(rg_desktop_button_available(LEFT_BUTTON,&unchanged)==ROBOTGO_MOUSE_OK);
	readable=false; native_error=0;
	assert(rg_desktop_button_available(LEFT_BUTTON,NULL)==ROBOTGO_MOUSE_INJECTION_FAILED);
#endif
	return 0;
}
