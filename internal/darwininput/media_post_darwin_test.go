package darwininput

import (
	"errors"
	"testing"
)

func TestMediaSubmissionWithDetachedQuartz(t *testing.T) {
	const source, ownedEvent = 1, 2
	trusted, stamped, posts := false, false, 0
	// All framework calls are fakes; no TCC query, desktop or event posting.
	s := &nativeSystem{
		isProcessTrusted: func() bool { return trusted },
		media: &nativeMediaFactory{setTimestamp: func(e uintptr, nanos uint64) {
			if e != ownedEvent || nanos == 0 {
				t.Fatal("incorrect event timestamp")
			}
			stamped = true
		}},
		eventPost: func(tap uint32, e uintptr) {
			if !stamped || tap != cgHIDEventTap || e != ownedEvent {
				t.Fatal("incorrect HID submission")
			}
			posts++
		},
	}
	if e, err := s.createMediaEvent(16, true); e != 0 || err == nil {
		t.Fatal("constructed an event without a private source")
	}
	if err := s.postMediaEvent(ownedEvent); err == nil {
		t.Fatal("accepted an absent source")
	}
	s.eventSource = source
	if err := s.postMediaEvent(0); err == nil {
		t.Fatal("accepted a null event")
	}
	if err := s.postMediaEvent(ownedEvent); !errors.Is(err, ErrPermission) || stamped || posts != 0 {
		t.Fatalf("denial posted or mutated an event: %v", err)
	}
	trusted = true
	if err := s.postMediaEvent(ownedEvent); err != nil || posts != 1 {
		t.Fatalf("detached submission: %v, posts=%d", err, posts)
	}
}
