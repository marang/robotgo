#pragma once
#include "darwin_key_source_c.h"

enum robotgo_mac_key_action { ROBOTGO_MAC_DOWN, ROBOTGO_MAC_UP, ROBOTGO_MAC_TAP };
enum { ROBOTGO_MAC_MEDIA_KEY_OFFSET = 1000 };

static CGEventFlags robotgo_mac_momentary_modifier(MMKeyCode code) {
	switch (code) {
	case K_META:    case K_RMETA:    return MOD_META;
	case K_ALT:     case K_RALT:     return MOD_ALT;
	case K_CONTROL: case K_RCONTROL: return MOD_CONTROL;
	case K_SHIFT:   case K_RSHIFT:   return MOD_SHIFT;
	default: return 0;
	}
}

static CGEventRef robotgo_mac_physical_key_event(CGEventSourceRef source,
	MMKeyCode code, bool down, MMKeyFlags flags) {
	CGEventRef event = CGEventCreateKeyboardEvent(source, code, down);
	if (event != NULL) {
		/* Preserve Quartz's type (including FlagsChanged). On release the
		 * caller's remaining modifier mask is authoritative, even if zero.
		 * Caps Lock is a latch, not a momentary modifier. */
		CGEventFlags modifier = robotgo_mac_momentary_modifier(code);
		if (flags != 0 || (!down && modifier != 0)) {
			CGEventFlags mask = (CGEventFlags)flags | (down ? modifier : 0);
			if (code == K_CAPSLOCK) {
				/* The caller supplies companion modifiers, not the latch. */
				mask |= CGEventGetFlags(event) & kCGEventFlagMaskAlphaShift;
			}
			CGEventSetFlags(event, mask);
		}
	}
	return event;
}

/* Construct the complete transaction before transferring any event to SendTo
 * (which consumes it). A failed tap must not strand a posted key-down. */
static int robotgo_mac_send_physical_key(MMKeyCode code, MMKeyFlags flags,
	uintptr pid, enum robotgo_mac_key_action action) {
	bool down = action != ROBOTGO_MAC_UP;
	int failure = down ? ROBOTGO_KEY_NOT_APPLIED : ROBOTGO_KEY_INJECTION_FAILED;
	CGEventSourceRef source = robotgo_mac_key_source();
	if (source == NULL) { return failure; }
	CGEventRef first = robotgo_mac_physical_key_event(source, code, down, flags);
	CGEventRef release = NULL;
	if (first != NULL && action == ROBOTGO_MAC_TAP) {
		release = robotgo_mac_physical_key_event(source, code, false, flags);
	}
	if (first == NULL || (action == ROBOTGO_MAC_TAP && release == NULL)) {
		if (first != NULL) { CFRelease(first); }
		CFRelease(source);
		return failure;
	}
	SendTo(pid, first);
	if (release != NULL) {
		microsleep(3.0);
		SendTo(pid, release);
	}
	CFRelease(source);
	return ROBOTGO_KEY_OK;
}
