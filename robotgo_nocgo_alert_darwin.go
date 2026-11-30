//go:build !cgo && !ios

package robotgo

import (
	"errors"
	"fmt"

	"go.izoone.com/robotgo/internal/darwinalert"
)

func showPureGoNativeAlert(title, message, defaultLabel, cancelLabel string) (bool, error) {
	result, err := darwinalert.Show(title, message, defaultLabel, cancelLabel)
	if errors.Is(err, darwinalert.ErrUnavailable) {
		return false, fmt.Errorf("%w: %w", ErrNotSupported, err)
	}
	return result, err
}
