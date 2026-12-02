//go:build darwin && !cgo

package darwininput

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// This fixture only inspects events constructed in this process. It does not
// start a media player, listen for input, or qualify global delivery.
func TestDarwinMediaEventConstruction(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_DARWIN_MEDIA_CONSTRUCTION") != "1" {
		t.Skip("set ROBOTGO_REQUIRE_DARWIN_MEDIA_CONSTRUCTION=1 to check native media construction")
	}
	t.Run("AppKitRoundTrip", func(t *testing.T) {
		// Each Objective-C pool must be drained on the thread that created it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		input, err := openNativeSystem()
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := input.Close(); err != nil {
				t.Error(err)
			}
		}()
		system := input.(*nativeSystem)
		system.eventPost = func(uint32, uintptr) { t.Fatal("constructor attempted to post an event") }
		system.eventPostToPID = func(int32, uintptr) { t.Fatal("constructor attempted PID delivery") }

		// Load the reader independently of the production AppKit adapter.
		app, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := purego.Dlclose(app); err != nil {
				t.Error(err)
			}
		}()
		var sourceFromEvent func(uintptr) uintptr
		var sourceStateID func(uintptr) int32
		var eventType func(uintptr) uint32
		purego.RegisterLibFunc(&sourceFromEvent, system.coreGraphicsHandle, "CGEventCreateSourceFromEvent")
		purego.RegisterLibFunc(&sourceStateID, system.coreGraphicsHandle, "CGEventSourceGetSourceStateID")
		purego.RegisterLibFunc(&eventType, system.coreGraphicsHandle, "CGEventGetType")
		privateID := sourceStateID(system.eventSource)
		if privateID == 0 || privateID == 1 { // combined-session and HID-system tables
			t.Fatalf("expected a private source table, got %d", privateID)
		}
		poolClass := objc.ID(objc.GetClass("NSAutoreleasePool"))
		eventClass := objc.ID(objc.GetClass("NSEvent"))
		if poolClass == 0 || eventClass == 0 {
			t.Fatal("required AppKit classes unavailable")
		}
		newPool := func() objc.ID {
			pool := poolClass.Send(objc.RegisterName("new"))
			if pool == 0 {
				t.Fatal("could not create autorelease pool")
			}
			return pool
		}
		drain := objc.RegisterName("drain")
		check := func(code uint16, down bool, edgeBits int) {
			t.Helper()
			// The caller gets a +1 CGEvent, not a borrowed pointer to an
			// autoreleased NSEvent's storage. Read it only after pool drain.
			event, err := func() (uintptr, error) {
				pool := newPool()
				defer pool.Send(drain)
				return system.createMediaEvent(code, down)
			}()
			if event != 0 {
				defer system.cfRelease(event)
			}
			if err != nil || event == 0 {
				t.Fatalf("code %d down=%t: construction failed: %v", code, down, err)
			}
			if got := eventType(event); got != 14 { // NX_SYSDEFINED
				t.Fatalf("code %d down=%t: CGEvent type = %d, want 14", code, down, got)
			}
			source := sourceFromEvent(event)
			if source == 0 {
				t.Fatal("constructed event has no readable source")
			}
			defer system.cfRelease(source)
			if got := sourceStateID(source); got != privateID {
				t.Fatalf("source table = %d, want fixture's private table %d", got, privateID)
			}
			pool := newPool()
			defer pool.Send(drain)
			ns := eventClass.Send(objc.RegisterName("eventWithCGEvent:"), event)
			if ns == 0 {
				t.Fatal("AppKit could not decode the constructed CGEvent")
			}
			// data1/data2 are type-specific selectors; check type first.
			if got := objc.Send[uint](ns, objc.RegisterName("type")); got != 14 {
				t.Fatalf("NSEvent type = %d, want 14", got)
			}
			subtype := objc.Send[int16](ns, objc.RegisterName("subtype"))
			flags := objc.Send[uint](ns, objc.RegisterName("modifierFlags"))
			data1 := objc.Send[int](ns, objc.RegisterName("data1"))
			data2 := objc.Send[int](ns, objc.RegisterName("data2"))
			// NX_SUBTYPE_AUX_CONTROL_BUTTONS; bits 16+ identify the button.
			// The low word has the down/up edge and no repeat or extra bits.
			// Only the OS's non-coalescing flag is unrelated to modifier state.
			const nonCoalesced = 0x100 // NX_NONCOALSESCEDMASK (IOLLEvent.h).
			if subtype != 8 || flags&^nonCoalesced != 0 ||
				data1>>16 != int(code) || data1&0xffff != edgeBits || data2 != -1 {
				t.Fatalf("code %d down=%t: subtype=%d flags=%#x data1=%#x data2=%d",
					code, down, subtype, flags, data1, data2)
			}
		}
		// IOKit ev_keymap.h: volume, display brightness, mute, transport,
		// keyboard illumination. Play and pause share one native toggle code.
		for _, code := range []uint16{0, 1, 2, 3, 7, 16, 17, 18, 21, 22, 23} {
			check(code, true, 0x0a00)
			check(code, false, 0x0b00)
		}
	})
}
