/* Create-only fixture. SendTo inspects and releases only the synthetic event
 * supplied to it. Neither mode links a posting function or queries key state. */
#ifdef NDEBUG
#undef NDEBUG
#endif
#include <assert.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>

enum { ROBOTGO_KEY_OK, ROBOTGO_KEY_INJECTION_FAILED = 3, ROBOTGO_KEY_NOT_APPLIED = 8 };

#ifdef ROBOTGO_DARWIN_SDK
#include "../key/keypress.h"
#else
typedef uintptr_t uintptr;
typedef unsigned MMKeyCode, MMKeyFlags, CGEventFlags, CGEventType;
enum { K_RETURN, K_META, K_RMETA, K_ALT, K_RALT, K_CONTROL, K_RCONTROL,
       K_SHIFT, K_RSHIFT, K_CAPSLOCK };
enum { MOD_META = 1, MOD_ALT = 2, MOD_CONTROL = 4, MOD_SHIFT = 8 };
enum { kCGEventFlagMaskAlphaShift = 16 };
enum { kCGEventKeyDown, kCGEventKeyUp, kCGEventFlagsChanged, kCGEventSourceStateHIDSystemState };
typedef struct Source { bool live; double interval; } *CGEventSourceRef;
typedef struct Event { bool live; CGEventFlags flags; CGEventType type; } *CGEventRef;
static struct Source source;
static struct Event event_slots[2];
static bool fail_source;
static int fail_event, create_count;
/* A deliberately stale, nonzero auto-filled mask distinguishable from any
 * supported modifier. In SDK mode no inherited HID flags are inspected. */
enum { stale_flags = 0xff };
static CGEventFlags capslock_flags[2] = {stale_flags, stale_flags};

static CGEventSourceRef CGEventSourceCreate(int state) {
	assert(state == kCGEventSourceStateHIDSystemState && !source.live);
	if (fail_source) { return NULL; }
	source.live = true;
	source.interval = 0.25;
	return &source;
}
static void CGEventSourceSetLocalEventsSuppressionInterval(CGEventSourceRef s, double interval) {
	assert(s == &source && s->live);
	s->interval = interval;
}
static double CGEventSourceGetLocalEventsSuppressionInterval(CGEventSourceRef s) {
	assert(s == &source && s->live);
	return s->interval;
}
static CGEventRef CGEventCreateKeyboardEvent(CGEventSourceRef s, MMKeyCode code, bool down) {
	assert(s == &source && s->live && s->interval == 0.0);
	if (++create_count == fail_event) { return NULL; }
	CGEventRef e = &event_slots[down ? 0 : 1];
	assert(!e->live);
	e->live = true;
	e->flags = code == K_CAPSLOCK ? capslock_flags[down ? 0 : 1] : stale_flags;
	e->type = code == K_RETURN ? (down ? kCGEventKeyDown : kCGEventKeyUp) : kCGEventFlagsChanged;
	return e;
}
static void CGEventSetFlags(CGEventRef e, CGEventFlags flags) { assert(e->live); e->flags = flags; }
static CGEventFlags CGEventGetFlags(CGEventRef e) { assert(e->live); return e->flags; }
static CGEventType CGEventGetType(CGEventRef e) { assert(e->live); return e->type; }
static void CFRelease(void *ref) {
	if (ref == &source) { assert(source.live); source.live = false; return; }
	CGEventRef e = ref;
	assert((e == &event_slots[0] || e == &event_slots[1]) && e->live);
	e->live = false;
}
#endif

static unsigned count, delays;
static uintptr target;
static bool inspect_flags;
static CGEventType types[2];
static CGEventFlags masks[2];
static void SendTo(uintptr pid, CGEventRef event) {
	assert(pid == target && count < 2);
#ifndef ROBOTGO_DARWIN_SDK
	assert(source.live && source.interval == 0.0);
#endif
	types[count] = CGEventGetType(event);
	if (inspect_flags) { masks[count] = CGEventGetFlags(event); }
	count++;
	CFRelease(event);
}
static void microsleep(double delay) {
	assert(delay == 3.0 && count == 1);
	delays++;
}
#include "../key/darwin_key_event_c.h"

static int run(MMKeyCode code, MMKeyFlags flags, enum robotgo_mac_key_action action, bool inspect) {
	count = delays = 0;
	inspect_flags = inspect;
#ifndef ROBOTGO_DARWIN_SDK
	create_count = 0;
#endif
	int status = robotgo_mac_send_physical_key(code, flags, target, action);
#ifndef ROBOTGO_DARWIN_SDK
	assert(!source.live && !event_slots[0].live && !event_slots[1].live);
#endif
	return status;
}

int main(void) {
	CGEventSourceRef s = robotgo_mac_key_source();
	assert(s != NULL && CGEventSourceGetLocalEventsSuppressionInterval(s) == 0.0);
	CFRelease(s);
	assert(run(K_RETURN, MOD_ALT, ROBOTGO_MAC_TAP, true) == ROBOTGO_KEY_OK);
	assert(count == 2 && delays == 1 && types[0] == kCGEventKeyDown && types[1] == kCGEventKeyUp);
	assert(masks[0] == MOD_ALT && masks[1] == MOD_ALT);

	target = 42; /* Synthetic target; SendTo never calls the OS. */
	const struct { MMKeyCode code; CGEventFlags mask; } modifiers[] = {
		{K_META, MOD_META}, {K_RMETA, MOD_META}, {K_ALT, MOD_ALT}, {K_RALT, MOD_ALT},
		{K_CONTROL, MOD_CONTROL}, {K_RCONTROL, MOD_CONTROL}, {K_SHIFT, MOD_SHIFT}, {K_RSHIFT, MOD_SHIFT}
	};
	for (size_t i = 0; i < sizeof(modifiers)/sizeof(modifiers[0]); i++) {
		MMKeyCode code = modifiers[i].code;
		MMKeyFlags remaining = modifiers[i].mask == MOD_SHIFT ? MOD_ALT : MOD_SHIFT;
		assert(run(code, remaining, ROBOTGO_MAC_TAP, true) == ROBOTGO_KEY_OK);
		assert(count == 2 && types[0] == kCGEventFlagsChanged && types[1] == kCGEventFlagsChanged);
		assert(masks[0] == (remaining | modifiers[i].mask) && masks[1] == remaining);
		assert(run(code, 0, ROBOTGO_MAC_UP, true) == ROBOTGO_KEY_OK);
		assert(count == 1 && types[0] == kCGEventFlagsChanged && masks[0] == 0);
	}
	assert(run(K_CAPSLOCK, 0, ROBOTGO_MAC_TAP, false) == ROBOTGO_KEY_OK);
	assert(count == 2 && types[0] == kCGEventFlagsChanged && types[1] == kCGEventFlagsChanged);
#ifndef ROBOTGO_DARWIN_SDK
	assert(run(K_RETURN, 0, ROBOTGO_MAC_TAP, true) == ROBOTGO_KEY_OK);
	assert(masks[0] == stale_flags && masks[1] == stale_flags);
	assert(run(K_CAPSLOCK, 0, ROBOTGO_MAC_UP, true) == ROBOTGO_KEY_OK && masks[0] == stale_flags);
	/* Exercise each edge with the latch both set and clear. Keep the other
	 * auto-filled bits stale so copying the whole event mask fails too. */
	for (unsigned latched_edge = 0; latched_edge < 2; latched_edge++) {
		capslock_flags[latched_edge] = stale_flags;
		capslock_flags[1 - latched_edge] = stale_flags & ~kCGEventFlagMaskAlphaShift;
		assert(run(K_CAPSLOCK, MOD_SHIFT, ROBOTGO_MAC_TAP, true) == ROBOTGO_KEY_OK);
		assert(count == 2 && types[0] == kCGEventFlagsChanged && types[1] == kCGEventFlagsChanged);
		assert(masks[latched_edge] == (MOD_SHIFT | kCGEventFlagMaskAlphaShift));
		assert(masks[1 - latched_edge] == MOD_SHIFT);
	}
	assert(run(K_META, 0, ROBOTGO_MAC_DOWN, true) == ROBOTGO_KEY_OK && masks[0] == stale_flags);
	fail_source = true;
	assert(run(K_META, 0, ROBOTGO_MAC_DOWN, false) == ROBOTGO_KEY_NOT_APPLIED && count == 0);
	assert(create_count == 0);
	fail_source = false;
	fail_event = 1;
	assert(run(K_META, 0, ROBOTGO_MAC_UP, false) == ROBOTGO_KEY_INJECTION_FAILED && count == 0);
	assert(run(K_META, 0, ROBOTGO_MAC_TAP, false) == ROBOTGO_KEY_NOT_APPLIED && count == 0);
	fail_event = 2;
	assert(run(K_META, 0, ROBOTGO_MAC_TAP, false) == ROBOTGO_KEY_NOT_APPLIED && count == 0 && delays == 0);
#endif
	puts("Darwin physical keyboard construction passed (no input posted)");
	return 0;
}
