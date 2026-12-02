package darwininput

import (
	"errors"
	"fmt"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const appKitFramework = "/System/Library/Frameworks/AppKit.framework/AppKit"

type nativeMediaFactory struct {
	mediaFactory
	appKit, objcRuntime uintptr
	setTimestamp        func(uintptr, uint64)
}

func openMediaFactory(coreGraphics uintptr) (*nativeMediaFactory, error) {
	f := &nativeMediaFactory{}
	var err error
	f.appKit, err = purego.Dlopen(appKitFramework, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("%w: load AppKit: %w", ErrUnsupported, err)
	}
	f.objcRuntime, err = purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: load Objective-C runtime: %w", ErrUnsupported, err), f.close())
	}
	var getClass, selector func(string) uintptr
	for _, fn := range []struct {
		handle uintptr
		name   string
		target any
	}{
		{f.objcRuntime, "objc_getClass", &getClass},
		{f.objcRuntime, "sel_registerName", &selector},
		{f.objcRuntime, "objc_msgSend", &f.sendID},
		{f.objcRuntime, "objc_msgSend", &f.sendVoid},
		{f.objcRuntime, "objc_msgSend", &f.sendOther},
		{coreGraphics, "CGEventCreateCopy", &f.copyEvent},
		{coreGraphics, "CGEventSetSource", &f.setSource},
		{coreGraphics, "CGEventSetTimestamp", &f.setTimestamp},
	} {
		address, err := purego.Dlsym(fn.handle, fn.name)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%w: resolve %s: %w", ErrUnsupported, fn.name, err), f.close())
		}
		purego.RegisterFunc(fn.target, address)
	}
	f.poolClass, f.eventClass = getClass("NSAutoreleasePool"), getClass("NSEvent")
	f.newPool, f.drainPool, f.cg = selector("new"), selector("drain"), selector("CGEvent")
	f.otherEvent = selector("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:")
	if f.poolClass == 0 || f.eventClass == 0 || f.newPool == 0 || f.drainPool == 0 || f.cg == 0 || f.otherEvent == 0 {
		return nil, errors.Join(fmt.Errorf("%w: missing AppKit media event API", ErrUnsupported), f.close())
	}
	return f, nil
}

func (f *nativeMediaFactory) close() error {
	var err error
	if f.appKit != 0 {
		err = purego.Dlclose(f.appKit)
		f.appKit = 0
	}
	if f.objcRuntime != 0 {
		err = errors.Join(err, purego.Dlclose(f.objcRuntime))
		f.objcRuntime = 0
	}
	return err
}

func (system *nativeSystem) createMediaEvent(code uint16, down bool) (uintptr, error) {
	if system.eventSource == 0 {
		return 0, errors.New("missing private media event source")
	}
	if system.media == nil {
		f, err := openMediaFactory(system.coreGraphicsHandle)
		if err != nil {
			return 0, err
		}
		system.media = f
	}
	return system.media.create(system.eventSource, code, down)
}

func (system *nativeSystem) postMediaEvent(event uintptr) error {
	if event == 0 || system.eventSource == 0 || system.media == nil {
		return errors.New("missing owned macOS media event or source")
	}
	if !system.isProcessTrusted() {
		return ErrPermission
	}
	// A held release may have been prepared long before it is submitted.
	var now unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &now); err != nil {
		return fmt.Errorf("timestamp macOS media event: %w", err)
	}
	system.media.setTimestamp(event, uint64(now.Nano()))
	system.eventPost(cgHIDEventTap, event) // void: submission is not a hardware-effect receipt.
	return nil
}

func (system *nativeSystem) releaseMediaEvent(event uintptr) { system.cfRelease(event) }
