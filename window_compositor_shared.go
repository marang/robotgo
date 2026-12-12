package robotgo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	commandpkg "go.izoone.com/robotgo/internal/command"
)

const (
	windowBackendSway             = "sway"
	windowBackendHypr             = "hyprland"
	windowBackendWlroots          = "wlroots-generic"
	windowBackendCore             = "wayland-core"
	cmdSwayMsg                    = "swaymsg"
	cmdHyprCtl                    = "hyprctl"
	cmdWlrCtl                     = "wlrctl"
	argJSON                       = "-j"
	argRawJSON                    = "-r"
	argType                       = "-t"
	argGetTree                    = "get_tree"
	argActiveWindow               = "activewindow"
	swayNodeTypeContainer         = "con"
	swayNodeTypeFloatingContainer = "floating_con"
	windowCommandTimeout          = 2 * time.Second
)

var (
	errWindowTitleUnavailable    = errors.New("window title unavailable from compositor backend")
	errWindowIdentityUnavailable = errors.New("window identity unavailable from selected backend")
	errInvalidWindowCommandBound = errors.New("invalid window command timeout")
	runWindowCommand             = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return commandpkg.Output(ctx, name, args...)
	}
)

func hasCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func waylandWindowNotSupported(op string) error {
	return fmt.Errorf("%w: %s on Wayland", ErrNotSupported, op)
}

func runBoundedWindowCommand(name string, args ...string) ([]byte, error) {
	return runWindowCommandWithin(windowCommandTimeout, name, args...)
}

func runWindowCommandWithin(
	timeout time.Duration,
	name string,
	args ...string,
) ([]byte, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("%w: %s", errInvalidWindowCommandBound, timeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	output, err := runWindowCommand(ctx, name, args...)
	if err == nil {
		return output, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
		err = errors.Join(err, ctxErr)
	}
	return output, err
}

type compositorWindowRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"width"`
	H int `json:"height"`
}

func (rect compositorWindowRect) publicRect() Rect {
	return Rect{
		Point: Point{X: rect.X, Y: rect.Y},
		Size:  Size{W: rect.W, H: rect.H},
	}
}

type swayWindowProperties struct {
	Class    string `json:"class"`
	Instance string `json:"instance"`
}

type swayTreeNode struct {
	Name             string                `json:"name"`
	Type             string                `json:"type"`
	Focused          bool                  `json:"focused"`
	PID              *int                  `json:"pid"`
	AppID            *string               `json:"app_id"`
	WindowProperties *swayWindowProperties `json:"window_properties"`
	Rect             compositorWindowRect  `json:"rect"`
	WindowRect       compositorWindowRect  `json:"window_rect"`
	Nodes            []swayTreeNode        `json:"nodes"`
	FloatingNodes    []swayTreeNode        `json:"floating_nodes"`
}

func findFocusedSwayWindow(node swayTreeNode) (swayTreeNode, bool) {
	if node.Focused &&
		(node.Type == swayNodeTypeContainer ||
			node.Type == swayNodeTypeFloatingContainer) {
		return node, true
	}
	for _, child := range node.Nodes {
		if focused, ok := findFocusedSwayWindow(child); ok {
			return focused, true
		}
	}
	for _, child := range node.FloatingNodes {
		if focused, ok := findFocusedSwayWindow(child); ok {
			return focused, true
		}
	}
	return swayTreeNode{}, false
}

func getSwayActiveWindow() (swayTreeNode, error) {
	out, err := runBoundedWindowCommand(cmdSwayMsg, argType, argGetTree, argRawJSON)
	if err != nil {
		return swayTreeNode{}, fmt.Errorf("query sway tree: %w", err)
	}
	var root swayTreeNode
	if err := json.Unmarshal(out, &root); err != nil {
		return swayTreeNode{}, fmt.Errorf("invalid sway tree json: %w", err)
	}
	node, ok := findFocusedSwayWindow(root)
	if !ok {
		return swayTreeNode{}, errors.New("sway tree has no focused window")
	}
	return node, nil
}

func getSwayActiveWindowTitle() (string, error) {
	node, err := getSwayActiveWindow()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowTitleUnavailable, err)
	}
	if strings.TrimSpace(node.Name) == "" {
		return "", errWindowTitleUnavailable
	}
	return node.Name, nil
}

func getSwayActiveWindowPID() (int, error) {
	if !hasCommand(cmdSwayMsg) {
		return 0, waylandWindowNotSupported("get active window pid (swaymsg unavailable)")
	}
	node, err := getSwayActiveWindow()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	if node.PID == nil || *node.PID <= 0 {
		return 0, fmt.Errorf(
			"%w: sway response omitted a valid active-window pid",
			errWindowIdentityUnavailable,
		)
	}
	return *node.PID, nil
}

func getSwayActiveWindowAppID() (string, error) {
	if !hasCommand(cmdSwayMsg) {
		return "", waylandWindowNotSupported("get active window app id (swaymsg unavailable)")
	}
	node, err := getSwayActiveWindow()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	if node.AppID != nil {
		if appID := strings.TrimSpace(*node.AppID); appID != "" {
			return appID, nil
		}
	}
	if node.WindowProperties != nil {
		if class := strings.TrimSpace(node.WindowProperties.Class); class != "" {
			return class, nil
		}
		if instance := strings.TrimSpace(node.WindowProperties.Instance); instance != "" {
			return instance, nil
		}
	}
	return "", fmt.Errorf(
		"%w: sway response omitted active-window app_id and window_properties.class",
		errWindowIdentityUnavailable,
	)
}

type hyprlandActiveWindow struct {
	Title            string `json:"title"`
	Class            string `json:"class"`
	InitialClass     string `json:"initialClass"`
	PID              *int   `json:"pid"`
	At               []int  `json:"at"`
	Size             []int  `json:"size"`
	Fullscreen       *int   `json:"fullscreen"`
	FullscreenClient *int   `json:"fullscreenClient"`
}

func getHyprlandActiveWindow() (hyprlandActiveWindow, error) {
	out, err := runBoundedWindowCommand(cmdHyprCtl, argActiveWindow, argJSON)
	if err != nil {
		return hyprlandActiveWindow{}, err
	}
	var info hyprlandActiveWindow
	if err := json.Unmarshal(out, &info); err != nil {
		return hyprlandActiveWindow{}, fmt.Errorf("invalid hyprland json: %w", err)
	}
	return info, nil
}

func getHyprlandActiveWindowTitle() (string, error) {
	info, err := getHyprlandActiveWindow()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowTitleUnavailable, err)
	}
	if strings.TrimSpace(info.Title) == "" {
		return "", errWindowTitleUnavailable
	}
	return info.Title, nil
}

func getHyprlandActiveWindowPID() (int, error) {
	if !hasCommand(cmdHyprCtl) {
		return 0, waylandWindowNotSupported("get active window pid (hyprctl unavailable)")
	}
	info, err := getHyprlandActiveWindow()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	if info.PID == nil || *info.PID <= 0 {
		return 0, fmt.Errorf(
			"%w: hyprland response omitted a valid active-window pid",
			errWindowIdentityUnavailable,
		)
	}
	return *info.PID, nil
}

func getHyprlandActiveWindowAppID() (string, error) {
	if !hasCommand(cmdHyprCtl) {
		return "", waylandWindowNotSupported("get active window app id (hyprctl unavailable)")
	}
	info, err := getHyprlandActiveWindow()
	if err != nil {
		return "", fmt.Errorf("%w: %w", errWindowIdentityUnavailable, err)
	}
	if class := strings.TrimSpace(info.Class); class != "" {
		return class, nil
	}
	if initialClass := strings.TrimSpace(info.InitialClass); initialClass != "" {
		return initialClass, nil
	}
	return "", fmt.Errorf(
		"%w: hyprland response omitted active-window class",
		errWindowIdentityUnavailable,
	)
}

func waylandActiveWindowAppID() (string, error) {
	switch compositor := detectWaylandCompositor(); compositor {
	case compositorSway:
		return getSwayActiveWindowAppID()
	case compositorHyprland:
		return getHyprlandActiveWindowAppID()
	default:
		if compositor == "" {
			return "", waylandWindowNotSupported("get active window app id")
		}
		return "", fmt.Errorf("%w (compositor=%s)", waylandWindowNotSupported("get active window app id"), compositor)
	}
}

func waylandActiveWindowTitle() (string, error) {
	switch compositor := detectWaylandCompositor(); compositor {
	case compositorSway:
		if !hasCommand(cmdSwayMsg) {
			return "", waylandWindowNotSupported("get window title (swaymsg unavailable)")
		}
		return getSwayActiveWindowTitle()
	case compositorHyprland:
		if !hasCommand(cmdHyprCtl) {
			return "", waylandWindowNotSupported("get window title (hyprctl unavailable)")
		}
		return getHyprlandActiveWindowTitle()
	default:
		if compositor == "" {
			return "", waylandWindowNotSupported("get window title")
		}
		return "", fmt.Errorf("%w (compositor=%s)", waylandWindowNotSupported("get window title"), compositor)
	}
}

func waylandActiveWindowPID() (int, error) {
	switch compositor := detectWaylandCompositor(); compositor {
	case compositorSway:
		return getSwayActiveWindowPID()
	case compositorHyprland:
		return getHyprlandActiveWindowPID()
	default:
		if compositor == "" {
			return 0, waylandWindowNotSupported("get active window pid")
		}
		return 0, fmt.Errorf("%w (compositor=%s)", waylandWindowNotSupported("get active window pid"), compositor)
	}
}
