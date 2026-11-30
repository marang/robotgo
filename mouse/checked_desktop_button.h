/* Read-only check used both before a desktop move-click and at each press. */
#pragma once
static int rg_desktop_button_available(MMMouseButton button, const MMPointInt32 *target) {
#if defined(IS_WINDOWS)
	/* A zero key state alone is not evidence that we can see the input desktop. */
	POINT current;
	if (!GetCursorPos(&current)) return GetLastError() == ERROR_ACCESS_DENIED ?
		ROBOTGO_MOUSE_PERMISSION_DENIED : ROBOTGO_MOUSE_INJECTION_FAILED;
	if (target && (current.x != target->x || current.y != target->y)) return ROBOTGO_MOUSE_INJECTION_FAILED;
	int key = button == LEFT_BUTTON ? VK_LBUTTON : button == RIGHT_BUTTON ? VK_RBUTTON : VK_MBUTTON;
	return (GetAsyncKeyState(key) & 0x8000) ? ROBOTGO_MOUSE_OWNERSHIP_CONFLICT : ROBOTGO_MOUSE_OK;
#elif defined(IS_MACOSX)
	(void)target; /* Quartz events carry their explicit destination. */
	if (!AXIsProcessTrusted()) return ROBOTGO_MOUSE_PERMISSION_DENIED;
	return CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, (CGMouseButton)button) ?
		ROBOTGO_MOUSE_OWNERSHIP_CONFLICT : ROBOTGO_MOUSE_OK;
#else
	(void)button; (void)target;
	return ROBOTGO_MOUSE_UNSUPPORTED;
#endif
}
