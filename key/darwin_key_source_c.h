#pragma once

/* Caller owns the source. Never fall back to a NULL/default source: its
 * local-event suppression interval would not be under our control. */
static inline CGEventSourceRef robotgo_mac_key_source(void) {
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (source != NULL) {
		CGEventSourceSetLocalEventsSuppressionInterval(source, 0.0);
	}
	return source;
}
