package darwinalert

import (
	"reflect"
	"strings"
	"testing"
)

func TestOwnedNotification(t *testing.T) {
	for _, tc := range []struct {
		name        string
		response    uintptr
		receiveCode int32
		cancelCode  int32
		want        bool
		fail        bool
		wantCancel  bool
	}{
		{"default", 0, 0, 0, true, false, false},
		{"alternate-with-extra-flags", 0x101, 0, 0, false, false, false},
		{"dismissed", 3, 0, 0, false, false, false},
		{"unrequested-third-button", 2, 0, 0, false, true, false},
		{"receive-failed", 0, -7, 0, false, true, true},
		{"cleanup-also-failed", 0, -7, -8, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const owned = 42
			var actions []string
			handle := func(action string, ref uintptr) {
				if ref != owned {
					t.Fatalf("%s targeted ref %d", action, ref)
				}
				actions = append(actions, action)
			}
			f := notificationAPI{
				receiveResponse: func(ref uintptr, timeout float64, response *uintptr) int32 {
					handle("receive", ref)
					if timeout != 0 {
						t.Fatal("user interaction must have no automatic timeout")
					}
					*response = tc.response
					return tc.receiveCode
				},
				cancelNotification: func(ref uintptr) int32 { handle("cancel", ref); return tc.cancelCode },
				release:            func(ref uintptr) { handle("release", ref) },
			}
			got, err := f.waitOwnedNotification(owned, true)
			wantActions := []string{"receive", "release"}
			if tc.wantCancel {
				wantActions = []string{"receive", "cancel", "release"}
			}
			if got != tc.want || (err != nil) != tc.fail || !reflect.DeepEqual(actions, wantActions) {
				t.Fatalf("got (%t,%v), actions %v; want (%t, error=%t), %v", got, err, actions, tc.want, tc.fail, wantActions)
			}
			if tc.cancelCode != 0 && (!strings.Contains(err.Error(), "status -7") || !strings.Contains(err.Error(), "status -8")) {
				t.Fatalf("combined error lost original receive or cleanup failure: %v", err)
			}
		})
	}
}

func TestNotificationWithoutResponseIsNotAUserChoice(t *testing.T) {
	f := notificationAPI{
		receiveResponse:    func(uintptr, float64, *uintptr) int32 { return 0 },
		cancelNotification: func(uintptr) int32 { return 0 },
		release:            func(uintptr) {},
	}
	if got, err := f.waitOwnedNotification(42, true); got || err == nil {
		t.Fatal("a successful receive with no response flags is not acceptance or rejection")
	}
}

func TestAppKitModalResults(t *testing.T) {
	for _, tc := range []struct {
		code      int
		alternate bool
		want      bool
		fail      bool
	}{
		{1000, false, true, false}, {1000, true, true, false},
		{1001, true, false, false}, {1001, false, false, true},
		{0, true, false, false}, {-1001, true, false, true}, {-1001, false, false, true},
		{1002, true, false, true}, {-1000, false, false, true},
	} {
		got, err := appKitResult(tc.code, tc.alternate)
		if got != tc.want || (err != nil) != tc.fail {
			t.Errorf("code %d alternate=%t: (%t,%v), want (%t,error=%t)", tc.code, tc.alternate, got, err, tc.want, tc.fail)
		}
	}
}

func TestNotificationDescriptionAndPartialFailureCleanup(t *testing.T) {
	for _, tc := range []struct {
		name       string
		alternate  string
		noDict     bool
		failString int
		status     int32
		ref        uintptr
		wantSet    []string
	}{
		{"only-default", "", false, 0, 0, 84, []string{"", "💬", "続く"}},
		{"alternate-label", "戻る", false, 0, 0, 84, []string{"", "💬", "続く", "戻る"}},
		{"dictionary-failed", "", true, 0, 0, 0, nil},
		{"label-allocation-failed", "戻る", false, 3, 0, 0, []string{"", "💬"}},
		{"native-create-failed", "", false, 0, -9, 0, []string{"", "💬", "続く"}},
		{"missing-ref", "", false, 0, 0, 0, []string{"", "💬", "続く"}},
		{"failure-with-ref", "", false, 0, -9, 84, []string{"", "💬", "続く"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const dict = 42
			var added []string
			values := map[uintptr]string{}
			owned := map[uintptr]bool{}
			created, canceled := 0, 0
			f := notificationAPI{
				keys: [4]uintptr{5, 6, 7, 8}, keyCallbacks: 17, valueCallbacks: 19,
				createDictionary: func(allocator uintptr, capacity int, keys, vals uintptr) uintptr {
					if allocator != 0 || capacity != 0 || keys != 17 || vals != 19 {
						t.Fatal("dictionary not configured to retain its keys and values")
					}
					if tc.noDict {
						return 0
					}
					owned[dict] = true
					return dict
				},
				createString: func(_ uintptr, s string, encoding uint32) uintptr {
					if encoding != 0x08000100 || tc.failString == len(added)+1 {
						return 0
					}
					ref := uintptr(100 + len(added))
					values[ref], owned[ref] = s, true
					return ref
				},
				setValue: func(d, key, ref uintptr) {
					if d != dict || key != uintptr(5+len(added)) || !owned[ref] {
						t.Fatal("unexpected description entry")
					}
					added = append(added, values[ref])
				},
				create: func(_ uintptr, lifetime float64, flags uintptr, status *int32, d uintptr) uintptr {
					created++
					if lifetime != 0 || flags != 1 || d != dict || !owned[d] {
						t.Fatal("unexpected native alert options")
					}
					*status = tc.status
					if tc.ref != 0 {
						owned[tc.ref] = true
					}
					return tc.ref
				},
				cancelNotification: func(ref uintptr) int32 {
					if ref != tc.ref || !owned[ref] {
						t.Fatal("attempted to cancel a foreign or released notification")
					}
					canceled++
					return 0
				},
				release: func(ref uintptr) {
					if !owned[ref] {
						t.Fatalf("released unowned ref %d", ref)
					}
					delete(owned, ref)
				},
			}
			ref, err := f.createNotification("", "💬", "続く", tc.alternate, 0)
			wantCreate := !tc.noDict && tc.failString == 0
			wantTransfer := wantCreate && tc.ref != 0 && tc.status == 0
			wantCancel := wantCreate && tc.ref != 0 && tc.status != 0
			if wantTransfer && ref == tc.ref {
				f.release(ref) // successful creation transfers the notification to its caller
			}
			if (err == nil) != wantTransfer || (ref != 0) != wantTransfer || len(owned) != 0 ||
				(created == 1) != wantCreate || (canceled == 1) != wantCancel || !reflect.DeepEqual(added, tc.wantSet) {
				t.Fatalf("ref=%d error=%v created=%d canceled=%d unreleased=%v fields=%q", ref, err, created, canceled, owned, added)
			}
		})
	}
}
