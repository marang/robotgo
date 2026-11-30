package darwininput

import "testing"

// Mimic the Objective-C factory and reference lifetimes without loading any
// frameworks. The Darwin-only construction fixture separately checks the ABI.
func TestMediaFactoryPayloadAndLifetime(t *testing.T) {
	for name, code := range mediaTestKeys {
		for _, down := range []bool{true, false} {
			state := 0x0b
			if down {
				state = 0x0a
			}
			for _, fail := range []string{"", "pool", "event", "bridge", "copy"} {
				const poolClass, eventClass, newSel, drainSel, otherSel, cgSel = 1, 2, 3, 4, 5, 6
				const pool, event, borrowed, owned, privateSource = 10, 11, 12, 13, 14
				poolLive, bound := false, false
				factory := &mediaFactory{
					poolClass: poolClass, eventClass: eventClass, newPool: newSel, drainPool: drainSel,
					otherEvent: otherSel, cg: cgSel,
					sendID: func(obj, sel uintptr) uintptr {
						switch {
						case obj == poolClass && sel == newSel && !poolLive:
							if fail == "pool" {
								return 0
							}
							poolLive = true
							return pool
						case obj == event && sel == cgSel && poolLive:
							if fail == "bridge" {
								return 0
							}
							return borrowed
						default:
							t.Fatal("invalid object, selector or lifetime")
							return 0
						}
					},
					sendOther: func(obj, sel uintptr, kind uint, loc point, flags uint, timestamp float64,
						window int, context uintptr, subtype int16, d1, d2 int) uintptr {
						if !poolLive || obj != eventClass || sel != otherSel || kind != 14 || loc != (point{}) ||
							flags != uint(state)<<8 || timestamp != 0 || window != 0 || context != 0 || subtype != 8 ||
							d1>>16 != int(code) || (d1>>8)&255 != state || d1&255 != 0 || d2 != -1 {
							t.Fatalf("%s: invalid system-defined event arguments", name)
						}
						if fail == "event" {
							return 0
						}
						return event
					},
					copyEvent: func(obj uintptr) uintptr {
						if obj != borrowed || !poolLive {
							t.Fatal("copy outside borrowed lifetime")
						}
						if fail == "copy" {
							return 0
						}
						return owned
					},
					setSource: func(obj, source uintptr) {
						if obj != owned || source != privateSource || !poolLive {
							t.Fatal("did not bind the owned copy to private source")
						}
						bound = true
					},
					sendVoid: func(obj, sel uintptr) {
						if obj != pool || sel != drainSel || !poolLive {
							t.Fatal("invalid autorelease cleanup")
						}
						poolLive = false
					},
				}
				got, err := factory.create(privateSource, code, down)
				if poolLive || (fail == "") != bound || (fail == "") != (err == nil) ||
					(fail == "" && got != owned) || (fail != "" && got != 0) {
					t.Fatalf("%s down=%t fail=%s: event=%d bound=%t live=%t err=%v", name, down, fail, got, bound, poolLive, err)
				}
			}
		}
	}
}

func TestMediaFactoryRejectsUnboundAndUnmapped(t *testing.T) {
	f := &mediaFactory{} // No native call is permitted.
	for _, test := range []struct {
		source uintptr
		code   uint16
	}{{0, 16}, {23, 6}, {23, 65535}} {
		if event, err := f.create(test.source, test.code, true); event != 0 || err == nil {
			t.Fatalf("source=%d code=%d: got %d, %v", test.source, test.code, event, err)
		}
	}
}
