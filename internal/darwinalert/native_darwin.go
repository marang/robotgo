//go:build !ios

package darwinalert

import (
	"errors"
	"fmt"

	"github.com/ebitengine/purego"
)

const coreFoundation = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"

type foundation struct {
	notificationAPI
	handle uintptr
}

// Show uses AppKit only when the caller already owns an active app main loop.
// The CF service works for ordinary CLI programs and background goroutines.
func Show(title, message, defaultLabel, cancelLabel string) (accepted bool, err error) {
	if handled, result, appErr := tryAppKit(title, message, defaultLabel, cancelLabel); handled || appErr != nil {
		return result, appErr
	}
	f, err := openNotificationFallback()
	if err != nil {
		return false, err
	}
	defer collectClose(&accepted, &err, f.close)
	ref, err := f.createNotification(title, message, defaultLabel, cancelLabel, 0)
	if err != nil {
		return false, err
	}
	return f.waitOwnedNotification(ref, cancelLabel != "")
}

func collectClose(accepted *bool, prior *error, closeFn func() error) {
	if err := closeFn(); err != nil {
		*accepted = false
		*prior = errors.Join(*prior, err)
	}
}

func openLibrary(path string) (uintptr, error) {
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, fmt.Errorf("%w: load %s: %w", ErrUnavailable, path, err)
	}
	return h, nil
}

func symbol(handle uintptr, name string) (uintptr, error) {
	p, err := purego.Dlsym(handle, name)
	if err != nil || p == 0 {
		return 0, fmt.Errorf("%w: resolve %s: %v", ErrUnavailable, name, err)
	}
	return p, nil
}

func bind(handle uintptr, name string, target any) error {
	p, err := symbol(handle, name)
	if err == nil {
		purego.RegisterFunc(target, p)
	}
	return err
}

func globalRef(handle uintptr, name string) (uintptr, error) {
	// For a data symbol dlsym returns the address of the exported object
	// pointer. Use that ABI directly, preserving a legitimately nil NSApp.
	var lookup func(uintptr, string) *uintptr
	if err := bind(purego.RTLD_DEFAULT, "dlsym", &lookup); err != nil {
		return 0, err
	}
	p := lookup(handle, name)
	if p == nil {
		return 0, fmt.Errorf("%w: missing data symbol %s", ErrUnavailable, name)
	}
	return *p, nil
}

func openFoundation() (*foundation, error) {
	h, err := openLibrary(coreFoundation)
	if err != nil {
		return nil, err
	}
	f := &foundation{handle: h}
	for _, s := range []struct {
		name string
		dst  any
	}{
		{"CFStringCreateWithCString", &f.createString}, {"CFDictionaryCreateMutable", &f.createDictionary},
		{"CFDictionarySetValue", &f.setValue}, {"CFUserNotificationCreate", &f.create},
		{"CFUserNotificationReceiveResponse", &f.receiveResponse}, {"CFUserNotificationCancel", &f.cancelNotification},
		{"CFRelease", &f.release},
	} {
		if err := bind(h, s.name, s.dst); err != nil {
			return nil, errors.Join(err, f.close())
		}
	}
	// These two globals are callback structs; CF expects their addresses.
	if f.keyCallbacks, err = symbol(h, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		return nil, errors.Join(err, f.close())
	}
	if f.valueCallbacks, err = symbol(h, "kCFTypeDictionaryValueCallBacks"); err != nil {
		return nil, errors.Join(err, f.close())
	}
	for i, name := range [...]string{"kCFUserNotificationAlertHeaderKey", "kCFUserNotificationAlertMessageKey",
		"kCFUserNotificationDefaultButtonTitleKey", "kCFUserNotificationAlternateButtonTitleKey"} {
		f.keys[i], err = globalRef(h, name)
		if err != nil || f.keys[i] == 0 {
			return nil, errors.Join(fmt.Errorf("%w: missing %s", ErrUnavailable, name), err, f.close())
		}
	}
	return f, nil
}

func (f *foundation) close() error { return purego.Dlclose(f.handle) }
