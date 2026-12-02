//go:build !cgo

package robotgo

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsAlertUsesWideTextStockButtonsAndCheckedResults(t *testing.T) {
	const title, message = "質問 🪟", "続行しますか? 🧪"
	failure := windows.ERROR_ACCESS_DENIED
	for _, test := range []struct {
		cancel    string
		result    int32
		nativeErr error
		want      bool
		wantErr   bool
	}{
		{"", 1, nil, true, false},
		{"abbrechen", 2, nil, false, false},
		{"", 0, failure, false, true},
		{"", 0, nil, false, true},
		{"", 99, nil, false, true},
	} {
		accepted, err := windowsAlertWith(title, message, test.cancel,
			func(owner windows.HWND, text, caption *uint16, style uint32) (int32, error) {
				wantStyle := uint32(windows.MB_OK)
				if test.cancel != "" {
					wantStyle = windows.MB_OKCANCEL
				}
				if owner != 0 || windows.UTF16PtrToString(text) != message ||
					windows.UTF16PtrToString(caption) != title || style != wantStyle {
					t.Fatal("unexpected owner, Unicode text, caption or native button style")
				}
				return test.result, test.nativeErr
			})
		if accepted != test.want || (err != nil) != test.wantErr || (test.nativeErr != nil && !errors.Is(err, test.nativeErr)) {
			t.Fatalf("result %d: got %v, %v", test.result, accepted, err)
		}
	}
	for _, in := range [][2]string{{"x\x00y", message}, {title, "x\x00y"}} {
		accepted, err := windowsAlertWith(in[0], in[1], "", func(windows.HWND, *uint16, *uint16, uint32) (int32, error) {
			t.Fatal("native API called for unrepresentable text")
			return 0, nil
		})
		if err == nil || accepted {
			t.Fatal("accepted unrepresentable UTF-16 argument")
		}
	}
}
