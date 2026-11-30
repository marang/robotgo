// Package darwinalert implements the native macOS dialog used by Pure-Go builds.
package darwinalert

import (
	"errors"
	"fmt"
)

// ErrUnavailable means that a required native interface could not be resolved.
var ErrUnavailable = errors.New("macOS native alert interface unavailable")

type notificationAPI struct {
	keys                         [4]uintptr // header, message, default, alternate
	keyCallbacks, valueCallbacks uintptr
	createString                 func(uintptr, string, uint32) uintptr
	createDictionary             func(uintptr, int, uintptr, uintptr) uintptr
	setValue                     func(uintptr, uintptr, uintptr)
	create                       func(uintptr, float64, uintptr, *int32, uintptr) uintptr
	receiveResponse              func(uintptr, float64, *uintptr) int32
	cancelNotification           func(uintptr) int32
	release                      func(uintptr)
}

// createNotification transfers one owned CFUserNotification to its caller.
// An unanswered notification must be canceled (not merely released).
func (f *notificationAPI) createNotification(title, message, defaultLabel, cancelLabel string, lifetimeSeconds float64) (uintptr, error) {
	dict := f.createDictionary(0, 0, f.keyCallbacks, f.valueCallbacks)
	if dict == 0 {
		return 0, errors.New("could not create alert description")
	}
	defer f.release(dict)
	for i, value := range []string{title, message, defaultLabel, cancelLabel} {
		if i == 3 && value == "" {
			break // Do not advertise an alternate button for an OK-only alert.
		}
		const utf8Encoding = 0x08000100 // kCFStringEncodingUTF8
		s := f.createString(0, value, utf8Encoding)
		if s == 0 {
			return 0, errors.New("could not create alert string")
		}
		f.setValue(dict, f.keys[i], s)
		f.release(s) // The dictionary's kCFType callbacks retain the value.
	}
	const noteAlert = 1 // kCFUserNotificationNoteAlertLevel
	status := int32(-1)
	ref := f.create(0, lifetimeSeconds, noteAlert, &status, dict)
	if status != 0 || ref == 0 {
		err := fmt.Errorf("could not create user notification (status %d)", status)
		if ref != 0 {
			err = errors.Join(err, f.cancel(ref))
			f.release(ref)
		}
		return 0, err
	}
	return ref, nil
}

func (f *notificationAPI) cancel(ref uintptr) error {
	if status := f.cancelNotification(ref); status != 0 {
		return fmt.Errorf("cancel owned user notification: status %d", status)
	}
	return nil
}

func (f *notificationAPI) waitOwnedNotification(ref uintptr, hasAlternate bool) (bool, error) {
	defer f.release(ref)
	// The default button is zero. A successful native return without an
	// output value must never be mistaken for the user accepting the alert.
	const missing = ^uintptr(0)
	response := missing
	if status := f.receiveResponse(ref, 0, &response); status != 0 {
		return false, errors.Join(fmt.Errorf("receive user notification: status %d", status), f.cancel(ref))
	}
	if response == missing {
		return false, errors.Join(errors.New("user notification returned no response"), f.cancel(ref))
	}
	switch response & 3 { // The two low bits identify the button; higher bits are accessory state.
	case 0: // kCFUserNotificationDefaultResponse
		return true, nil
	case 1: // kCFUserNotificationAlternateResponse
		if hasAlternate {
			return false, nil
		}
	case 3: // kCFUserNotificationCancelResponse (dismissed without a button)
		return false, nil
	}
	return false, fmt.Errorf("unexpected user notification response %d", response&3)
}
