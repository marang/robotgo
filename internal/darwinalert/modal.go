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
	case 0: // NSModalResponseCancel: dismissed without accepting.
		return false, nil
	case -1000, -1001: // stopModal or abortModal interrupted the session.
		return false, fmt.Errorf("AppKit modal session interrupted (response %d)", response)
	}
	return false, fmt.Errorf("unexpected AppKit modal response %d", response)
}
