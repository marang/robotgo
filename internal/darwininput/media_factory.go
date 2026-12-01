package darwininput

import (
	"errors"
	"fmt"
	"runtime"
)

const (
	nsSystemDefined     = 14
	nxAuxControlButtons = 8
	nxMediaKeyDown      = 10
	nxMediaKeyUp        = 11
)

// LP64 Objective-C method signatures, including the hidden receiver and
// selector. NSPoint is two CGFloat (float64); NSInteger and NSUInteger are
// signed and unsigned pointer-sized integers, respectively.
type mediaFactory struct {
	poolClass, eventClass              uintptr
	newPool, drainPool, otherEvent, cg uintptr
	sendID                             func(uintptr, uintptr) uintptr
	sendVoid                           func(uintptr, uintptr)
	sendOther                          func(uintptr, uintptr, uint, point, uint, float64, int, uintptr, int16, int, int) uintptr
	copyEvent                          func(uintptr) uintptr
	setSource                          func(uintptr, uintptr)
}

// create returns a +1 CGEvent independent of the thread-local pool, without
// posting, consulting the physical desktop or requesting consent.
func (factory *mediaFactory) create(source uintptr, code uint16, down bool) (uintptr, error) {
	if source == 0 {
		return 0, errors.New("missing private media event source")
	}
	supported := false
	for _, mapped := range mediaKeyCodes {
		if code == mapped {
			supported = true
			break
		}
	}
	if !supported {
		return 0, fmt.Errorf("%w: unmapped macOS media key code %d", ErrUnsupported, code)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := factory.sendID(factory.poolClass, factory.newPool)
	if pool == 0 {
		return 0, errors.New("cannot create media event autorelease pool")
	}
	defer factory.sendVoid(pool, factory.drainPool)
	state := nxMediaKeyUp
	if down {
		state = nxMediaKeyDown
	}
	// NX_SYSDEFINED stores the key edge in the compound payload. NSEvent's
	// modifierFlags are a separate field (e.g. 0x100 means non-coalesced,
	// not key-up). This API accepts no modifiers for media keys.
	data1 := int(code)<<16 | state<<8
	event := factory.sendOther(factory.eventClass, factory.otherEvent, nsSystemDefined,
		point{}, 0, 0, 0, 0, nxAuxControlButtons, data1, -1)
	if event == 0 {
		return 0, errors.New("cannot create system-defined macOS media event")
	}
	// Both +otherEventWithType:... and -CGEvent return autoreleased objects.
	// Copy the CGEvent before draining; never release either borrowed value.
	borrowed := factory.sendID(event, factory.cg)
	if borrowed == 0 {
		return 0, errors.New("cannot bridge macOS media event to CoreGraphics")
	}
	owned := factory.copyEvent(borrowed)
	if owned == 0 {
		return 0, errors.New("cannot copy macOS media event")
	}
	factory.setSource(owned, source)
	return owned, nil
}
