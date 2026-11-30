//go:build cgo && linux && x11integration && !wayland

package robotgo

import "errors"

// RetainCheckedX11PressForIntegrationTest simulates an up request failing
// before dispatch. The press, connection and both ownership ledgers are real.
func RetainCheckedX11PressForIntegrationTest() error {
	unlock := lockLinuxMouse()
	defer unlock()
	_, err := runCheckedNativePointerOperation(DisplayServerX11, func() error {
		return runCheckedDragLocked("left", DisplayServerX11, func(server DisplayServer, name string, down bool) error {
			if !down {
				return errors.New("fixture withheld first X11 release")
			}
			return nativeCheckedDragToggle(server, name, down)
		}, func() error { return nil })
	})
	return err
}
