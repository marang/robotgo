package darwinalert

import "fmt"

func appKitResult(response int, hasAlternate bool) (bool, error) {
	switch response {
	case 1000: // NSAlertFirstButtonReturn
		return true, nil
	case 1001: // NSAlertSecondButtonReturn
		if hasAlternate {
			return false, nil
		}
	case 0, -1001: // NSModalResponseCancel, NSModalResponseAbort: dismissed without accepting.
		return false, nil
	}
	return false, fmt.Errorf("unexpected AppKit modal response %d", response)
}
