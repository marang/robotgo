//go:build cgo && linux && wayland && hyprlandintegration

package robotgo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	envRequireHyprlandE2E = "ROBOTGO_REQUIRE_HYPRLAND_E2E"
	envHyprlandIsolated   = "ROBOTGO_HYPRLAND_ISOLATED"
	envHyprlandRuntimeDir = "XDG_RUNTIME_DIR"
	envHyprlandDesktop    = "XDG_CURRENT_DESKTOP"
	envHyprlandSession    = "XDG_SESSION_TYPE"
	envHyprlandDRMDevice  = "ROBOTGO_HYPRLAND_DRM_DEVICE"
	envHyprlandDRMDriver  = "ROBOTGO_HYPRLAND_DRM_DRIVER"
	hyprlandFixtureTitle  = "wev"
	hyprlandFixtureX      = 120
	hyprlandFixtureY      = 80
	hyprlandFixtureWidth  = 480
	hyprlandFixtureHeight = 320
	hyprlandOutputWidth   = 1280
	hyprlandOutputHeight  = 720
	hyprlandFixtureWait   = 5 * time.Second
)

type hyprlandMonitorIdentity struct {
	Name   string  `json:"name"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Scale  float64 `json:"scale"`
}

type hyprlandFixture struct {
	command *exec.Cmd
	cancel  context.CancelFunc
	done    chan error
	once    sync.Once
}

func TestHyprlandWindowRuntime(t *testing.T) {
	requireIsolatedHyprland(t)
	fixture := startHyprlandFixture(t)
	waitForHyprlandFixture(t, fixture.command.Process.Pid)
	waitForHyprlandFixtureGeometry(t)

	title, err := GetTitleE()
	if err != nil {
		t.Fatalf("query Hyprland fixture title: %v", err)
	}
	if title != hyprlandFixtureTitle {
		t.Fatalf("active Hyprland title = %q, want %q", title, hyprlandFixtureTitle)
	}
	pid, err := GetPidE()
	if err != nil {
		t.Fatalf("query Hyprland fixture pid: %v", err)
	}
	if pid != fixture.command.Process.Pid {
		t.Fatalf("active Hyprland pid = %d, want fixture pid %d", pid, fixture.command.Process.Pid)
	}

	var zero Handle
	if handle, activeErr := GetActiveE(); handle != zero ||
		!errors.Is(activeErr, ErrNotSupported) {
		t.Fatalf(
			"active Hyprland handle = %#v, %v; want zero and ErrNotSupported",
			handle,
			activeErr,
		)
	}
	if _, _, _, _, clientErr := GetClientE(0); !errors.Is(clientErr, ErrNotSupported) {
		t.Fatalf("Hyprland client geometry error = %v, want ErrNotSupported", clientErr)
	}
	if _, _, _, _, targetErr := GetBoundsE(os.Getpid()); !errors.Is(targetErr, ErrNotSupported) {
		t.Fatalf("pid-specific Hyprland bounds error = %v, want ErrNotSupported", targetErr)
	}

	capability := GetLinuxCapabilities().Window
	if !capability.Available || capability.Backend != windowBackendHypr {
		t.Fatalf("Hyprland window capability = %+v", capability)
	}
	if err := CloseWindowE(); err != nil {
		t.Fatalf("close self-owned Hyprland fixture: %v", err)
	}
	fixture.close(t, true)
}

// Each fresh observer is a different process from the fixture injector. A
// cached command, or an API that always returns the seat's initial location,
// therefore cannot pass. Only synthetic points on the verified vkms output
// are used; do not print coordinates in hosted evidence.
func TestHyprlandLocationRuntime(t *testing.T) {
	requireIsolatedHyprland(t)
	defer CloseWaylandInput()
	for _, point := range [][2]int{{320, 180}, {960, 540}} {
		if err := moveVerifiedHyprlandFixturePointer(point[0], point[1], func(x, y int) error {
			return MoveImmediateE(x, y)
		}); err != nil {
			t.Fatalf("could not verify or position the isolated fixture pointer: %v", err)
		}
		var expected string
		for deadline := time.Now().Add(hyprlandFixtureWait); time.Now().Before(deadline); {
			var oracle struct{ X, Y *int }
			runHyprlandJSON(t, &oracle, "cursorpos")
			// Normalization to the virtual pointer's integer extent can differ
			// by one logical pixel. Both observers must still match exactly.
			if oracle.X != nil && oracle.Y != nil &&
				*oracle.X >= point[0]-1 && *oracle.X <= point[0]+1 &&
				*oracle.Y >= point[1]-1 && *oracle.Y <= point[1]+1 {
				expected = fmt.Sprintf("%d %d\n", *oracle.X, *oracle.Y)
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if expected == "" {
			t.Fatal("independent pointer oracle did not confirm the known logical target")
		}
		for _, observer := range []string{"observe-cgo", "observe-purego"} {
			ctx, cancel := context.WithTimeout(t.Context(), hyprlandFixtureWait)
			got, err := exec.CommandContext(ctx, filepath.Join(os.Getenv(envHyprlandRuntimeDir), observer)).Output()
			cancel()
			if err != nil || string(got) != expected {
				t.Fatalf("%s did not observe the fixture pointer", observer)
			}
		}
	}
}

func requireIsolatedHyprland(t *testing.T) {
	t.Helper()
	checks := map[string]string{
		envRequireHyprlandE2E: "1",
		envHyprlandIsolated:   "1",
		envHyprlandSession:    "wayland",
		envHyprlandDRMDriver:  "vkms",
	}
	for name, want := range checks {
		if got := os.Getenv(name); got != want {
			t.Fatalf("isolated Hyprland contract requires %s=%q, got %q", name, want, got)
		}
	}
	if os.Getenv(envDisplay) != "" {
		t.Fatal("isolated Hyprland contract requires DISPLAY to be unset")
	}
	if _, present := os.LookupEnv(cursorInheritedSocketEnv); present {
		t.Fatal("isolated Hyprland contract requires WAYLAND_SOCKET to be unset")
	}
	if !strings.EqualFold(os.Getenv(envHyprlandDesktop), "hyprland") {
		t.Fatal("isolated Hyprland contract requires the Hyprland desktop identity")
	}
	if os.Getenv(envHyprlandSignature) == "" {
		t.Fatal("isolated Hyprland instance signature is unavailable")
	}
	runtimeDirectory := filepath.Clean(os.Getenv(envHyprlandRuntimeDir))
	if !filepath.IsAbs(runtimeDirectory) || runtimeDirectory == string(filepath.Separator) {
		t.Fatal("isolated Hyprland runtime directory is invalid")
	}
	assertHyprlandSocketInRuntime(t, runtimeDirectory, os.Getenv(envWaylandDisplay))
	assertVirtualDRMIsolation(t)
	if _, err := os.Lstat("/dev/input"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("isolated Hyprland container exposes /dev/input: %v", err)
	}

	var monitors []hyprlandMonitorIdentity
	runHyprlandJSON(t, &monitors, "monitors")
	if len(monitors) != 1 {
		t.Fatalf("isolated Hyprland monitor count = %d, want 1", len(monitors))
	}
	monitor := monitors[0]
	if monitor.Name == "" || monitor.X != 0 || monitor.Y != 0 ||
		monitor.Width != hyprlandOutputWidth ||
		monitor.Height != hyprlandOutputHeight ||
		monitor.Scale != 1 {
		t.Fatalf("isolated Hyprland monitor identity is invalid: %+v", monitor)
	}

	var devices map[string]json.RawMessage
	runHyprlandJSON(t, &devices, "devices")
	for _, category := range []string{"mice", "keyboards", "tablets", "touch", "switches"} {
		raw, ok := devices[category]
		if !ok {
			continue
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("decode Hyprland %s devices: %v", category, err)
		}
		if len(entries) != 0 {
			t.Fatalf("isolated Hyprland exposes %d %s devices", len(entries), category)
		}
	}
	if DetectDisplayServer() != DisplayServerWayland {
		t.Fatal("isolated Hyprland did not select the Wayland backend")
	}
}

func assertVirtualDRMIsolation(t *testing.T) {
	t.Helper()
	device := filepath.Clean(os.Getenv(envHyprlandDRMDevice))
	if !strings.HasPrefix(device, "/dev/dri/card") ||
		device != os.Getenv(envHyprlandDRMDevice) {
		t.Fatalf("isolated Hyprland DRM device is invalid: %q", device)
	}
	info, err := os.Lstat(device)
	if err != nil || info.Mode()&os.ModeDevice == 0 ||
		info.Mode()&os.ModeCharDevice == 0 {
		t.Fatalf("isolated Hyprland DRM device is not a character device: %v", err)
	}
	entries, err := os.ReadDir("/dev/dri")
	if err != nil {
		t.Fatalf("read isolated DRM directory: %v", err)
	}
	if len(entries) != 1 || filepath.Join("/dev/dri", entries[0].Name()) != device {
		t.Fatalf("isolated Hyprland exposes unexpected DRM entries: %v", entries)
	}
	cardLink := filepath.Join(
		"/sys/class/drm",
		filepath.Base(device),
	)
	cardPath, err := filepath.EvalSymlinks(cardLink)
	pathPrefix := "/sys/devices/platform/vkms"
	pathSuffix := filepath.Join(string(filepath.Separator), "drm", filepath.Base(device))
	fauxPath := filepath.Join("/sys/devices/faux/vkms/drm", filepath.Base(device))
	moduleInfo, moduleErr := os.Stat("/sys/module/vkms")
	instance := strings.TrimSuffix(strings.TrimPrefix(cardPath, pathPrefix), pathSuffix)
	validPlatformPath := strings.HasPrefix(cardPath, pathPrefix) &&
		strings.HasSuffix(cardPath, pathSuffix) &&
		(instance == "" || strings.HasPrefix(instance, ".")) &&
		!strings.Contains(instance, string(filepath.Separator))
	if err != nil || moduleErr != nil || !moduleInfo.IsDir() ||
		(cardPath != fauxPath && !validPlatformPath) {
		t.Fatalf("isolated Hyprland DRM driver is not vkms: %q, %v", cardPath, err)
	}
}

func startHyprlandFixture(t *testing.T) *hyprlandFixture {
	t.Helper()
	for _, executable := range []string{"stdbuf", "wev"} {
		if _, err := exec.LookPath(executable); err != nil {
			t.Fatalf("%s fixture dependency is unavailable: %v", executable, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(
		ctx,
		"stdbuf", "-oL", "-eL",
		"wev",
		"-f", "xdg_surface",
	)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		cancel()
		t.Fatalf("start self-owned Hyprland fixture: %v", err)
	}
	fixture := &hyprlandFixture{
		command: command,
		cancel:  cancel,
		done:    make(chan error, 1),
	}
	go func() { fixture.done <- command.Wait() }()
	t.Cleanup(func() { fixture.close(t, false) })
	return fixture
}

func waitForHyprlandFixture(t *testing.T, fixturePID int) {
	t.Helper()
	deadline := time.Now().Add(hyprlandFixtureWait)
	for time.Now().Before(deadline) {
		info, err := getHyprlandActiveWindow()
		if err == nil && info.Title == hyprlandFixtureTitle &&
			info.PID != nil && *info.PID == fixturePID {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("self-owned Hyprland fixture did not become the active window")
}

func waitForHyprlandFixtureGeometry(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(hyprlandFixtureWait)
	for time.Now().Before(deadline) {
		x, y, width, height, err := GetBoundsE(0)
		if err == nil &&
			x == hyprlandFixtureX && y == hyprlandFixtureY &&
			width == hyprlandFixtureWidth && height == hyprlandFixtureHeight {
			legacyX, legacyY, legacyWidth, legacyHeight := GetBounds(0)
			if legacyX != x || legacyY != y ||
				legacyWidth != width || legacyHeight != height {
				t.Fatalf(
					"legacy Hyprland geometry = %d,%d %dx%d, error API = %d,%d %dx%d",
					legacyX, legacyY, legacyWidth, legacyHeight,
					x, y, width, height,
				)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	info, _ := getHyprlandActiveWindow()
	t.Fatalf(
		"self-owned Hyprland fixture geometry = at=%v size=%v, want %d,%d %dx%d",
		info.At,
		info.Size,
		hyprlandFixtureX,
		hyprlandFixtureY,
		hyprlandFixtureWidth,
		hyprlandFixtureHeight,
	)
}

func runHyprlandJSON(t *testing.T, destination any, request string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), windowCommandTimeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, cmdHyprCtl, request, argJSON).Output()
	if err != nil {
		t.Fatalf("bounded Hyprland %s query failed: %v", request, err)
	}
	if err := json.Unmarshal(output, destination); err != nil {
		t.Fatalf("decode sanitized Hyprland %s response: %v", request, err)
	}
}

func assertHyprlandSocketInRuntime(t *testing.T, runtimeDirectory, value string) {
	t.Helper()
	path := value
	if !filepath.IsAbs(path) {
		path = filepath.Join(runtimeDirectory, value)
	}
	clean := filepath.Clean(path)
	relative, err := filepath.Rel(runtimeDirectory, clean)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		t.Fatal("isolated Hyprland socket escapes its private runtime directory")
	}
	info, err := os.Lstat(clean)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatal("isolated Hyprland socket is unavailable")
	}
}

func (fixture *hyprlandFixture) close(t *testing.T, alreadyClosed bool) {
	t.Helper()
	fixture.once.Do(func() {
		if !alreadyClosed {
			select {
			case err := <-fixture.done:
				fixture.cancel()
				if err != nil {
					t.Errorf("self-owned Hyprland fixture exited before cleanup: %v", err)
				}
				return
			default:
			}
			fixture.cancel()
		}
		select {
		case <-fixture.done:
			fixture.cancel()
		case <-time.After(hyprlandFixtureWait):
			fixture.cancel()
			_ = fixture.command.Process.Kill()
			<-fixture.done
			t.Error("self-owned Hyprland fixture did not exit before timeout")
		}
	})
}
