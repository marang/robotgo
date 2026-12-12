package agent

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	robotgo "go.izoone.com/robotgo"
)

const (
	maxAgentAllowedWindows = 256
	maxAgentAppIDRunes     = 256
)

var allWindowTitleMatchModes = []WindowTitleMatchMode{
	WindowTitleMatchExact,
	WindowTitleMatchPrefix,
	WindowTitleMatchContains,
}

type appWindowTargetIdentity struct {
	appID         string
	expectedTitle string
	titleMatch    WindowTitleMatchMode
}

func validWindowTitleMatchMode(mode WindowTitleMatchMode) bool {
	switch mode {
	case WindowTitleMatchExact, WindowTitleMatchPrefix, WindowTitleMatchContains:
		return true
	default:
		return false
	}
}

func validWindowAppID(appID string) bool {
	if appID == "" || !utf8.ValidString(appID) ||
		utf8.RuneCountInString(appID) > maxAgentAppIDRunes ||
		strings.TrimSpace(appID) != appID {
		return false
	}
	for _, value := range appID {
		if unicode.IsControl(value) {
			return false
		}
	}
	return true
}

func (target WindowTarget) effectiveTitleMatch() WindowTitleMatchMode {
	if target.ExpectedTitle == "" {
		return ""
	}
	if target.TitleMatch == "" {
		return WindowTitleMatchExact
	}
	return target.TitleMatch
}

func (target WindowTarget) matchesTitle(liveTitle string) bool {
	if target.ExpectedTitle == "" {
		return target.AppID != ""
	}
	switch target.effectiveTitleMatch() {
	case WindowTitleMatchExact:
		return liveTitle == target.ExpectedTitle
	case WindowTitleMatchPrefix:
		return strings.HasPrefix(liveTitle, target.ExpectedTitle)
	case WindowTitleMatchContains:
		return strings.Contains(liveTitle, target.ExpectedTitle)
	default:
		return false
	}
}

func hasAllowedProcessWindow(policy Policy) bool {
	for identity := range policy.allowWindow {
		if identity.kind == WindowTargetProcess {
			return true
		}
	}
	return false
}

func hasExactNumericAllowedWindow(policy Policy) bool {
	for _, target := range policy.allowWindow {
		if target.effectiveTitleMatch() == WindowTitleMatchExact {
			return true
		}
	}
	return false
}

func policySupportsFocusGate(policy Policy) bool {
	return policy.AllowUnscopedFocus ||
		len(policy.allowAppWindow) > 0 ||
		hasAllowedProcessWindow(policy)
}

func supportsProcessTargetedKeyChord(capabilities robotgo.RuntimeCapabilities) bool {
	if !capabilities.Keyboard.Available {
		return false
	}
	if capabilities.Runtime.GOOS == goOSLinux || capabilities.Runtime.GOOS == "windows" {
		return false
	}
	return capabilities.Window.Available
}

func supportsActiveAppID(capabilities robotgo.RuntimeCapabilities) bool {
	if !capabilities.Window.Available {
		return false
	}
	switch capabilities.Runtime.GOOS {
	case goOSLinux:
		switch capabilities.Runtime.DisplayServer {
		case robotgo.DisplayServerWayland:
			return capabilities.Window.Backend == agentWindowBackendSway ||
				capabilities.Window.Backend == agentWindowBackendHyprland
		case robotgo.DisplayServerX11:
			return true
		default:
			return false
		}
	case "darwin", "windows":
		return false
	case "":
		return true
	default:
		return false
	}
}

func focusScopeModesForPolicy(
	policy Policy,
	capabilities robotgo.RuntimeCapabilities,
) []FocusScopeMode {
	if !capabilities.Keyboard.Available {
		return nil
	}
	modes := make([]FocusScopeMode, 0, 3)
	if hasAllowedProcessWindow(policy) && supportsProcessTargetedKeyChord(capabilities) {
		modes = append(modes, FocusScopeProcess)
	}
	if len(policy.allowAppWindow) > 0 && supportsActiveAppID(capabilities) {
		modes = append(modes, FocusScopeAppID)
	}
	if policy.AllowUnscopedFocus {
		modes = append(modes, FocusScopeUnscoped)
	}
	if len(modes) == 0 && !policy.AllowUnscopedFocus && len(policy.allowAppWindow) == 0 &&
		supportsProcessTargetedKeyChord(capabilities) {
		modes = append(modes, FocusScopeProcess)
	}
	return modes
}

func hasFocusScopeMode(modes []FocusScopeMode, want FocusScopeMode) bool {
	return slices.Contains(modes, want)
}

// authorizeFocusTarget checks whether the session policy authorizes a
// focus-gated operation for targetPID (positive numeric process target, or zero
// for app-identity / unscoped focus). Shared by keyboard.chord and upcoming
// relative-pointer and hold-lease operations.
func (s *Session) authorizeFocusTarget(targetPID int) error {
	if targetPID < 0 {
		return ErrPolicyDenied
	}
	if targetPID > 0 {
		identity := windowTargetIdentity{target: targetPID, kind: WindowTargetProcess}
		if _, allowed := s.policy.allowWindow[identity]; !allowed {
			return ErrPolicyDenied
		}
		return nil
	}
	if len(s.policy.allowAppWindow) > 0 || s.policy.AllowUnscopedFocus {
		return nil
	}
	return ErrPolicyDenied
}

// verifyFocusGate validates the live focused/target window against the session
// policy immediately before dispatching a focus-gated input operation.
func (s *Session) verifyFocusGate(targetPID int) error {
	if targetPID < 0 {
		return ErrPolicyDenied
	}
	if targetPID > 0 {
		identity := windowTargetIdentity{target: targetPID, kind: WindowTargetProcess}
		target, allowed := s.policy.allowWindow[identity]
		if !allowed {
			return ErrPolicyDenied
		}
		title, err := s.driver.WindowTitle(targetPID, WindowTargetProcess)
		if err != nil {
			return err
		}
		if !target.matchesTitle(title) {
			return ErrStaleTarget
		}
		return nil
	}
	if len(s.policy.allowAppWindow) > 0 {
		return s.verifyActiveAppWindow()
	}
	if s.policy.AllowUnscopedFocus {
		return nil
	}
	return ErrPolicyDenied
}

func (s *Session) verifyActiveAppWindow() error {
	appID, err := s.driver.ActiveWindowAppID()
	if err != nil {
		return err
	}
	var titleRequired []WindowTarget
	matchedApp := false
	for _, candidate := range s.policy.allowAppWindow {
		if candidate.AppID != appID {
			continue
		}
		matchedApp = true
		if candidate.ExpectedTitle == "" {
			return nil
		}
		titleRequired = append(titleRequired, candidate)
	}
	if !matchedApp {
		return ErrStaleTarget
	}
	title, err := s.driver.ActiveWindowTitle()
	if err != nil {
		return err
	}
	for _, candidate := range titleRequired {
		if candidate.matchesTitle(title) {
			return nil
		}
	}
	return ErrStaleTarget
}
