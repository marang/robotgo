/* Private macOS window mutations. Include after the platform AX/CF types. */
#ifndef ROBOTGO_AX_WINDOW_H_
#define ROBOTGO_AX_WINDOW_H_

#if defined(IS_MACOSX)
#include <stdint.h>

static inline bool robotgo_ax_has_role(AXUIElementRef element, CFStringRef expected) {
    if (element == NULL || CFGetTypeID(element) != AXUIElementGetTypeID()) {
        return false;
    }
    CFTypeRef role = NULL;
    AXError status = AXUIElementCopyAttributeValue(element, kAXRoleAttribute, &role);
    bool matches = status == kAXErrorSuccess && role != NULL &&
        CFGetTypeID(role) == CFStringGetTypeID() && CFEqual(role, expected);
    if (role != NULL) { CFRelease(role); }
    return matches;
}

static inline bool robotgo_ax_matches_pid_window(AXUIElementRef element, pid_t requested) {
    pid_t owner = 0;
    return robotgo_ax_has_role(element, kAXWindowRole) &&
        AXUIElementGetPid(element, &owner) == kAXErrorSuccess && owner == requested;
}

static inline AXUIElementRef robotgo_ax_copy_single_minimized_window(AXUIElementRef application,
                                                                     pid_t requested) {
    CFArrayRef windows = NULL;
    /* Two entries are enough to reject ambiguity, even for a large list. */
    AXError status = AXUIElementCopyAttributeValues(application, kAXWindowsAttribute, 0, 2, &windows);
    AXUIElementRef result = NULL;
    if (status == kAXErrorSuccess && windows != NULL && CFGetTypeID(windows) == CFArrayGetTypeID() &&
        CFArrayGetCount(windows) == 1) {
        AXUIElementRef candidate = (AXUIElementRef)CFArrayGetValueAtIndex(windows, 0);
        if (robotgo_ax_matches_pid_window(candidate, requested)) {
            CFTypeRef minimized = NULL;
            status = AXUIElementCopyAttributeValue(candidate, kAXMinimizedAttribute, &minimized);
            if (status == kAXErrorSuccess && minimized != NULL &&
                CFGetTypeID(minimized) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)minimized)) {
                result = (AXUIElementRef)CFRetain(candidate); /* The array owns the borrowed value. */
            }
            if (minimized != NULL) { CFRelease(minimized); }
        }
    }
    if (windows != NULL) { CFRelease(windows); }
    return result;
}

/* Check the unsigned input before narrowing it to Darwin's pid_t. */
static inline AXUIElementRef robotgo_ax_copy_pid_window_for_mutation(uintptr pid, bool restore) {
    if (pid == 0 || pid > INT32_MAX) { return NULL; }
    pid_t requested = (pid_t)pid;
    AXUIElementRef application = AXUIElementCreateApplication(requested);
    if (application == NULL) { return NULL; }
    const CFStringRef attributes[] = { kAXFocusedWindowAttribute, kAXMainWindowAttribute };
    AXUIElementRef result = NULL;
    for (unsigned i = 0; i < sizeof(attributes) / sizeof(attributes[0]); i++) {
        CFTypeRef candidate = NULL;
        AXError status = AXUIElementCopyAttributeValue(application, attributes[i], &candidate);
        if (status == kAXErrorSuccess &&
            robotgo_ax_matches_pid_window((AXUIElementRef)candidate, requested)) {
            result = (AXUIElementRef)candidate; /* Transfer the Copy ownership. */
            break;
        }
        if (candidate != NULL || (status != kAXErrorSuccess && status != kAXErrorNoValue &&
                                    status != kAXErrorAttributeUnsupported)) {
            restore = false; /* Only absence permits the restore fallback. */
        }
        if (candidate != NULL) { CFRelease(candidate); }
    }
    if (result == NULL && restore) {
        result = robotgo_ax_copy_single_minimized_window(application, requested);
    }
    CFRelease(application);
    return result;
}

/* Closing must target the same focused/main window as before. */
static inline AXUIElementRef robotgo_ax_copy_pid_window(uintptr pid) {
    return robotgo_ax_copy_pid_window_for_mutation(pid, false);
}

static inline bool robotgo_ax_minimize_pid(uintptr pid, bool state, bool allow_pid_restore) {
    AXUIElementRef window = robotgo_ax_copy_pid_window_for_mutation(pid, allow_pid_restore && !state);
    if (window == NULL) { return false; }
    AXError status = AXUIElementSetAttributeValue(window, kAXMinimizedAttribute,
        state ? kCFBooleanTrue : kCFBooleanFalse);
    CFRelease(window);
    return status == kAXErrorSuccess;
}

/* window is borrowed, including when supplied through a selected MData.
 * Never release it, resolve another window, or activate the application. */
static inline bool robotgo_ax_close_window(AXUIElementRef window) {
    if (!robotgo_ax_has_role(window, kAXWindowRole)) { return false; }
    pid_t owner = 0;
    if (AXUIElementGetPid(window, &owner) != kAXErrorSuccess || owner <= 0) {
        return false;
    }
    CFTypeRef button = NULL;
    AXError status = AXUIElementCopyAttributeValue(window, kAXCloseButtonAttribute, &button);
    pid_t button_owner = 0;
    bool closed = status == kAXErrorSuccess &&
        robotgo_ax_has_role((AXUIElementRef)button, kAXButtonRole) &&
        AXUIElementGetPid((AXUIElementRef)button, &button_owner) == kAXErrorSuccess &&
        button_owner == owner &&
        AXUIElementPerformAction((AXUIElementRef)button, kAXPressAction) == kAXErrorSuccess;
    if (button != NULL) { CFRelease(button); }
    return closed;
}

static inline bool robotgo_ax_close_pid(uintptr pid) {
    AXUIElementRef window = robotgo_ax_copy_pid_window(pid);
    if (window == NULL) { return false; }
    bool closed = robotgo_ax_close_window(window);
    CFRelease(window);
    return closed;
}
#endif
#endif
