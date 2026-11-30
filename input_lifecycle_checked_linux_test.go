package robotgo

import (
	"errors"
	"testing"

	inputportal "go.izoone.com/robotgo/input/portal"
)

func TestCheckedWaylandCloseReportsPortalFailure(t *testing.T) {
	session := installFakeHighLevelPortalSession(t, inputportal.DevicePointer)
	session.closeErr = errors.New("fixture portal close failed")
	if err := CloseWaylandInputE(); !errors.Is(err, session.closeErr) {
		t.Fatalf("lost portal cleanup error: %v", err)
	}
	if err := CloseWaylandInputE(); err != nil {
		t.Fatal(err)
	}
}
