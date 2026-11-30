//go:build darwin

package darwininput

import (
	"errors"
	"fmt"

	"github.com/ebitengine/purego"
)

func (system *nativeSystem) CheckPointerTarget(target point) error {
	// Resolve this added capability only for checked operations.
	addr, err := purego.Dlsym(system.coreGraphicsHandle, "CGGetDisplaysWithPoint")
	if err != nil {
		return fmt.Errorf("%w: resolve CGGetDisplaysWithPoint: %w", ErrUnsupported, err)
	}
	var containing func(point, uint32, *uint32, *uint32) int32
	purego.RegisterFunc(&containing, addr)
	var display, count uint32
	if code := containing(target, 1, &display, &count); code != 0 {
		return fmt.Errorf("CGGetDisplaysWithPoint: error %d", code)
	}
	if count == 0 {
		return errors.New("Quartz pointer target is outside all connected displays")
	}
	return nil
}
