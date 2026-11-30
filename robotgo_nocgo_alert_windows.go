//go:build !cgo

package robotgo

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

const (
	alertIDOK     int32 = 1 // WinUser.h: IDOK
	alertIDCancel int32 = 2 // WinUser.h: IDCANCEL
)

func showPureGoNativeAlert(title, message, _, cancelLabel string) (bool, error) {
	// User32 supplies localized stock labels. Never borrow the foreground
	// window of another application as this dialog's owner.
	return windowsAlertWith(title, message, cancelLabel, windows.MessageBox)
}

func windowsAlertWith(title, message, cancelLabel string,
	show func(windows.HWND, *uint16, *uint16, uint32) (int32, error),
) (bool, error) {
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false, fmt.Errorf("encode alert title: %w", err)
	}
	text, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return false, fmt.Errorf("encode alert message: %w", err)
	}
	style := uint32(windows.MB_OK)
	if cancelLabel != "" {
		style = windows.MB_OKCANCEL
	}
	response, err := show(0, text, caption, style)
	if err != nil {
		return false, fmt.Errorf("MessageBoxW: %w", err)
	}
	switch response {
	case alertIDOK:
		return true, nil
	case alertIDCancel:
		return false, nil
	case 0:
		return false, errors.New("MessageBoxW returned zero")
	default:
		return false, fmt.Errorf("unexpected MessageBoxW response %d", response)
	}
}
