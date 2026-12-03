//go:build linux

package x11input

import (
	"errors"
	"testing"
)

func closeCheckedTestBackend(t *testing.T, b *Backend) {
	t.Helper()
	if err := b.Close(); err != nil {
		t.Errorf("close synthetic X11 connection: %v", err)
	}
}

func TestCheckedSmoothRejectsUnreachableRootBeforeInput(t *testing.T) {
	server := newFakeX11Server()
	backend := newFakeBackend(server, func() string { return ":synthetic" })
	defer closeCheckedTestBackend(t, backend)
	sent := errors.New("unexpected synthetic input")
	server.fakeInputErr = sent
	for _, action := range []func() error{
		func() error { return backend.MoveSmoothChecked(1280, 0, false, 0, 0) },
		func() error { return backend.MoveSmoothChecked(0, -1, true, 0, 0) },
	} {
		if err := action(); err == nil || errors.Is(err, sent) {
			t.Fatalf("unreachable target was accepted or dispatched: %v", err)
		}
	}
	server.pointer.OtherScreen = true
	if err := backend.MoveSmoothChecked(1, 1, false, 0, 0); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("wrong selected root: %v", err)
	}
}

func TestCheckedSmoothDoesNotReportClippedSubmissionAsSuccess(t *testing.T) {
	server := newFakeX11Server()
	backend := newFakeBackend(server, func() string { return ":synthetic" })
	defer closeCheckedTestBackend(t, backend)
	server.ignoreMotion = true
	if err := backend.MoveSmoothChecked(1, 1, false, 0, 0); err == nil {
		t.Fatal("reported success without reaching target")
	}
}
