//go:build cgo

package robotgo

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

// An affinity failure is not a request for fallback: no already-open pointer
// on any backend may satisfy an operation addressed to a different endpoint.
var errCheckedPointerAffinity = fmt.Errorf("%w: cannot establish pointer endpoint identity", ErrNotSupported)

// Callers hold the mouse transaction lock. This guard is for acquisition, not
// for releasing a previously acquired button or closing its original handle.
func runCheckedNativePointerOperation(server DisplayServer, operation func() error) (bool, error) {
	return runCheckedNativePointerOperationAfter(server, nil, operation)
}

func runCheckedNativePointerOperationAfter(server DisplayServer, beforeProbe, operation func() error) (bool, error) {
	if err := checkedMouseSelectorError(server); err != nil {
		return false, errors.Join(errCheckedPointerAffinity, err)
	}
	unlock := lockNativeMouseDisplay(server)
	defer unlock()
	if beforeProbe != nil {
		if err := beforeProbe(); err != nil {
			return false, errors.Join(errCheckedPointerAffinity, err)
		}
	}
	if !checkedNativeEndpointMatchesLocked(server) {
		return false, errCheckedPointerAffinity
	}
	if err := ensureWaylandMouseReady(server); err != nil {
		return false, err
	}
	if !checkedNativeEndpointMatchesLocked(server) {
		return false, errCheckedPointerAffinity
	}
	return true, operation()
}

// Inspect the already-open connection without opening or closing a display.
// In particular, selectedDisplayServer cannot be called with the X11 lock
// held: an explicit display override may require it to take that lock again.
func checkedNativeEndpointMatchesLocked(server DisplayServer) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	detected := DetectDisplayServer()
	switch server {
	case DisplayServerWayland:
		return detected == server && (!nativeWaylandMouseCompiled() || nativeWaylandMouseEndpointMatches())
	case DisplayServerX11:
		if !nativeX11BackendCompiled() {
			return detected == server
		}
		if detected == DisplayServerWayland || checkedMouseSelectorError(server) != nil {
			return false
		}
		want := getXDisplayNameLocked()
		if want == "" {
			want = os.Getenv(envDisplay)
		}
		bound := nativeScrollX11NameLocked()
		return want != "" && (bound == "" || bound == want)
	default:
		return detected == server
	}
}
