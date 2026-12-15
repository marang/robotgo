//go:build linux && !cgo

package robotgo

import (
	"fmt"

	"go.izoone.com/robotgo/internal/windowbackend"
	"go.izoone.com/robotgo/internal/x11window"
)

var pureGoX11WindowBackend = x11window.NewNative(x11window.Config{
	ResolveDisplay: resolvePureGoX11Display,
})

func platformPureGoWindowBackend() windowbackend.Backend {
	if DetectDisplayServer() != DisplayServerX11 || pureGoX11EnvironmentConflict() {
		return nil
	}
	return pureGoX11WindowBackend
}

func platformPureGoWindowCapability() FeatureCapability {
	if DetectDisplayServer() == DisplayServerWayland {
		switch compositor := detectWaylandCompositor(); compositor {
		case compositorSway:
			available := swayQueryAvailable()
			reason := "compositor-specific backend selected with active-window identity query support"
			notes := "supports active-window title, PID, and app_id/class queries via native Sway IPC or swaymsg"
			if !available {
				reason = "sway backend selected but swaymsg command not found"
				notes = "install swaymsg to enable compositor-specific queries"
			}
			return FeatureCapability{
				Available: available,
				Backend:   windowBackendSway,
				Reason:    reason,
				Notes:     notes,
			}
		case compositorHyprland:
			available := hasCommand(cmdHyprCtl)
			reason := "compositor-specific backend selected with active-window identity query support"
			notes := "supports active-window title, PID, and class queries via hyprctl"
			if !available {
				reason = "hyprland backend selected but hyprctl command not found"
				notes = "install hyprctl to enable compositor-specific queries"
			}
			return FeatureCapability{
				Available: available,
				Backend:   windowBackendHypr,
				Reason:    reason,
				Notes:     notes,
			}
		default:
			return FeatureCapability{
				Reason: ErrNotSupported.Error(),
				Notes:  "Pure-Go X11 window control requires an X11-primary session; Wayland active-window queries are supported on Sway and Hyprland",
			}
		}
	}
	if DetectDisplayServer() != DisplayServerX11 {
		return FeatureCapability{
			Reason: ErrNotSupported.Error(),
			Notes:  "Pure-Go X11 window control requires an X11-primary session",
		}
	}
	if pureGoX11EnvironmentConflict() {
		return FeatureCapability{
			Backend: featureBackendPureGoX11,
			Reason:  envXDGSessionType + " selects Wayland while DISPLAY selects X11",
			Notes:   "Pure-Go X11 window control refuses implicit Xwayland fallback",
		}
	}
	return FeatureCapability{
		Available: true,
		Backend:   featureBackendPureGoX11,
		Reason:    "Pure-Go X11 window introspection and EWMH control are selected",
		Notes:     "runtime X server access is validated per operation; mutations require a consistent EWMH manager that advertises the operation; CloseWindowKill force fallback requires Linux pidfd support",
	}
}

func waylandActiveWindowIdentity() (ActiveWindowIdentity, error) {
	switch compositor := detectWaylandCompositor(); compositor {
	case compositorSway:
		return getSwayActiveWindowIdentity()
	case compositorHyprland:
		return getHyprlandActiveWindowIdentity()
	default:
		if compositor == "" {
			return ActiveWindowIdentity{}, waylandWindowNotSupported("get active window app id")
		}
		return ActiveWindowIdentity{}, fmt.Errorf("%w (compositor=%s)", waylandWindowNotSupported("get active window app id"), compositor)
	}
}

func pureGoActiveWindowIdentity() (ActiveWindowIdentity, error) {
	if DetectDisplayServer() == DisplayServerWayland {
		return waylandActiveWindowIdentity()
	}
	if DetectDisplayServer() != DisplayServerX11 || pureGoX11EnvironmentConflict() {
		return ActiveWindowIdentity{}, fmt.Errorf("%w: no active Linux window backend supports app-id queries", ErrNotSupported)
	}
	appID, title, err := pureGoX11WindowBackend.ActiveIdentity()
	if err != nil {
		return ActiveWindowIdentity{}, translatePureGoWindowError(err)
	}
	return ActiveWindowIdentity{AppID: appID, Title: title}, nil
}

func closePureGoPlatformWindow() error { return nil }
