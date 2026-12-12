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
			available := hasCommand(cmdSwayMsg)
			reason := "compositor-specific backend selected with active-window identity query support"
			notes := "supports active-window title, PID, and app_id/class queries via swaymsg"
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

func pureGoActiveWindowAppID() (string, error) {
	if DetectDisplayServer() == DisplayServerWayland {
		return waylandActiveWindowAppID()
	}
	if DetectDisplayServer() != DisplayServerX11 || pureGoX11EnvironmentConflict() {
		return "", fmt.Errorf("%w: no active Linux window backend supports app-id queries", ErrNotSupported)
	}
	handle, err := pureGoX11WindowBackend.Active()
	if err != nil {
		return "", translatePureGoWindowError(err)
	}
	appID, err := pureGoX11WindowBackend.AppID(handle)
	if err != nil {
		return "", translatePureGoWindowError(err)
	}
	return appID, nil
}

func closePureGoPlatformWindow() error { return nil }
