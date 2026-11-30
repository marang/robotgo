/* Exercise the actual CGO release ledger without opening any X connection. */
#include "../key/keypress_c.h"

static int sequence[8], calls, fail_key = 39;
Display *XGetMainDisplay(void) { return (Display *)(uintptr_t)1; }
unsigned long XGetMainDisplayGeneration(void) { return 7; }
int XGrabServer(Display *d) { (void)d; return 1; }
int XUngrabServer(Display *d) { (void)d; return 1; }
int XSync(Display *d, Bool discard) { (void)d; (void)discard; return 1; }
int XTestFakeKeyEvent(Display *d, unsigned int code, Bool press, unsigned long delay) {
    if (d != XGetMainDisplay() || press || delay || calls >= 8) abort();
    sequence[calls++] = (int)code;
    return (int)code != fail_key;
}

int main(void) {
    X_RESET_KEYBOARD_OWNERSHIP(7);
    RobotGoX11ToggleRecord *first = &robotgo_x11_toggle_records[0];
    RobotGoX11ToggleRecord *second = &robotgo_x11_toggle_records[1];
    first->active = second->active = true;
    first->resolved.keycode = 38;
    second->resolved.keycode = 39;
    first->resolved.modifiers[0] = second->resolved.modifiers[0] = 37;
    first->resolved.modifier_count = second->resolved.modifier_count = 1;
    robotgo_x11_owned_keycodes[38] = robotgo_x11_owned_keycodes[39] = 1;
    robotgo_x11_owned_keycodes[37] = 2;
    if (robotgo_x11_release_owned_keys() != ROBOTGO_KEY_INJECTION_FAILED ||
        calls != 3 || sequence[0] != 38 || sequence[1] != 39 || sequence[2] != 37 ||
        first->active || !second->active || second->resolved.keycode != 39 ||
        second->resolved.modifiers[0] != 0) return 1;
    /* A foreign client may now own 37 or 38: do not send either up again. */
    fail_key = 0;
    if (robotgo_x11_release_owned_keys() != ROBOTGO_KEY_OK ||
        calls != 4 || sequence[3] != 39 || second->active) return 2;
    return robotgo_x11_release_owned_keys() != ROBOTGO_KEY_OK || calls != 4;
}
