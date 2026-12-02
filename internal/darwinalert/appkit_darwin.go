//go:build !ios

package darwinalert

import (
	"errors"
	"runtime"

	"github.com/ebitengine/purego"
)

const (
	objcLibrary = "/usr/lib/libobjc.A.dylib"
	appKit      = "/System/Library/Frameworks/AppKit.framework/AppKit"
)

const (
	appKitSelected uint32 = iota + 1
	appKitCallingModal
	appKitReturnedModal
)

// Only send AppKit messages from a real main-thread caller. In particular,
// never dispatch synchronously to a main queue a CLI application may not run.
func tryAppKit(title, message, defaultLabel, cancelLabel string) (handled, accepted bool, err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var isMain func() int32
	if err := bind(purego.RTLD_DEFAULT, "pthread_main_np", &isMain); err != nil {
		return false, false, err
	}
	if isMain() == 0 {
		return false, false, nil
	}
	objc, err := openLibrary(objcLibrary)
	if err != nil {
		return false, false, err
	}
	defer collectClose(&accepted, &err, func() error { return purego.Dlclose(objc) })
	var class func(string) uintptr
	if err := bind(objc, "objc_getClass", &class); err != nil {
		return false, false, err
	}
	if class("NSApplication") == 0 {
		return false, false, nil // AppKit has not been loaded by the host.
	}
	appLib, err := openLibrary(appKit)
	if err != nil {
		return false, false, err
	}
	defer collectClose(&accepted, &err, func() error { return purego.Dlclose(appLib) })
	app, err := globalRef(appLib, "NSApp")
	if err != nil || app == 0 {
		return false, false, err // Never call +sharedApplication to create one.
	}
	var sel func(string) uintptr
	if err := bind(objc, "sel_registerName", &sel); err != nil {
		return false, false, err
	}
	msg, err := symbol(objc, "objc_msgSend")
	if err != nil {
		return false, false, err
	}
	var isRunning func(uintptr, uintptr) bool
	purego.RegisterFunc(&isRunning, msg)
	if !isRunning(app, sel("isRunning")) {
		return false, false, nil
	}
	recordFixtureAppKitStage(appKitSelected)

	// Fixed ABI signatures (all scalars); no global ObjC or AppKit setup.
	var object func(uintptr, uintptr) uintptr
	var objectWithString func(uintptr, uintptr, string) uintptr
	var objectWithRef func(uintptr, uintptr, uintptr) uintptr
	var setRef func(uintptr, uintptr, uintptr)
	var sendVoid func(uintptr, uintptr)
	var runModal func(uintptr, uintptr) int
	purego.RegisterFunc(&object, msg)
	purego.RegisterFunc(&objectWithString, msg)
	purego.RegisterFunc(&objectWithRef, msg)
	purego.RegisterFunc(&setRef, msg)
	purego.RegisterFunc(&sendVoid, msg)
	purego.RegisterFunc(&runModal, msg)
	poolClass, alertClass, stringClass := class("NSAutoreleasePool"), class("NSAlert"), class("NSString")
	if poolClass == 0 || alertClass == 0 || stringClass == 0 {
		return true, false, ErrUnavailable
	}
	pool := object(poolClass, sel("new"))
	if pool == 0 {
		return true, false, errors.New("could not create AppKit alert pool")
	}
	defer sendVoid(pool, sel("drain"))
	alert := object(alertClass, sel("new"))
	if alert == 0 {
		return true, false, errors.New("could not create AppKit alert")
	}
	defer sendVoid(alert, sel("release"))
	makeString := func(s string) uintptr { return objectWithString(stringClass, sel("stringWithUTF8String:"), s) }
	header, body, first := makeString(title), makeString(message), makeString(defaultLabel)
	if header == 0 || body == 0 || first == 0 {
		return true, false, errors.New("could not create AppKit alert string")
	}
	setRef(alert, sel("setMessageText:"), header)
	setRef(alert, sel("setInformativeText:"), body)
	addButton := sel("addButtonWithTitle:")
	if objectWithRef(alert, addButton, first) == 0 {
		return true, false, errors.New("could not add AppKit default button")
	}
	if cancelLabel != "" {
		alternate, escape := makeString(cancelLabel), makeString("\x1b")
		if alternate == 0 || escape == 0 {
			return true, false, errors.New("could not create AppKit alternate button string")
		}
		button := objectWithRef(alert, addButton, alternate)
		if button == 0 {
			return true, false, errors.New("could not add AppKit alternate button")
		}
		setRef(button, sel("setKeyEquivalent:"), escape)
	}
	runModalSelector := sel("runModal")
	recordFixtureAppKitStage(appKitCallingModal)
	response := runModal(alert, runModalSelector)
	recordFixtureAppKitStage(appKitReturnedModal)
	accepted, err = appKitResult(response, cancelLabel != "")
	if err != nil {
		// An interrupted modal session is not a button dismissal. Withdraw
		// only this alert's window before releasing it back to the host app.
		if window := object(alert, sel("window")); window != 0 {
			setRef(window, sel("orderOut:"), 0)
		}
	}
	return true, accepted, err
}
