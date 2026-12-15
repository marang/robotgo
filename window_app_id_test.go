package robotgo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const testEnvPath = "PATH"

func writeFakeExecutable(t *testing.T, dir, name string) {
	t.Helper()
	contents := []byte("#!/bin/sh\nexit 0\n")
	if runtime.GOOS == "windows" {
		name += ".bat"
		contents = []byte("@exit /b 0\r\n")
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, contents, 0o755); err != nil {
		t.Fatalf("write fake command %q: %v", name, err)
	}
}

func TestSwayActiveWindowAppID(t *testing.T) {
	tmp := t.TempDir()
	writeFakeExecutable(t, tmp, cmdSwayMsg)
	t.Setenv(testEnvPath, tmp)
	t.Setenv(envSwaySock, "")

	old := runWindowCommand
	t.Cleanup(func() { runWindowCommand = old })

	tests := []struct {
		name    string
		payload string
		want    string
		wantErr error
	}{
		{
			name: "native wayland app_id",
			payload: `{"type":"root","nodes":[{"type":"workspace","nodes":[` +
				`{"type":"con","focused":true,"pid":4242,"name":"model.FCStd* - FreeCAD","app_id":"org.freecad.FreeCAD"}` +
				`]}]}`,
			want: "org.freecad.FreeCAD",
		},
		{
			name: "xwayland window_properties class",
			payload: `{"type":"root","floating_nodes":[` +
				`{"type":"floating_con","focused":true,"pid":5151,"name":"Blender","app_id":null,"window_properties":{"class":"Blender","instance":"blender"}}` +
				`]}`,
			want: "Blender",
		},
		{
			name: "xwayland instance fallback when class empty",
			payload: `{"type":"root","nodes":[` +
				`{"type":"con","focused":true,"pid":5152,"name":"Terminal","app_id":"","window_properties":{"class":"","instance":"xterm"}}` +
				`]}`,
			want: "xterm",
		},
		{
			name: "missing app_id and window_properties fails closed",
			payload: `{"type":"root","nodes":[` +
				`{"type":"con","focused":true,"pid":5153,"name":"Untitled"}` +
				`]}`,
			wantErr: errWindowIdentityUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runWindowCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name != cmdSwayMsg || len(args) != 3 || args[0] != argType || args[1] != argGetTree || args[2] != argRawJSON {
					t.Fatalf("unexpected swaymsg call: %s %v", name, args)
				}
				return []byte(tc.payload), nil
			}
			got, err := getSwayActiveWindowIdentity()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || got.AppID != "" {
					t.Fatalf("getSwayActiveWindowIdentity() = %+v, %v; want %v", got, err, tc.wantErr)
				}
				return
			}
			if err != nil || got.AppID != tc.want {
				t.Fatalf("getSwayActiveWindowIdentity() = %+v, %v; want app_id %q, nil", got, err, tc.want)
			}
		})
	}
}

func TestHyprlandActiveWindowAppID(t *testing.T) {
	tmp := t.TempDir()
	writeFakeExecutable(t, tmp, cmdHyprCtl)
	t.Setenv(testEnvPath, tmp)

	old := runWindowCommand
	t.Cleanup(func() { runWindowCommand = old })

	tests := []struct {
		name    string
		payload string
		want    string
		wantErr error
	}{
		{
			name:    "class present",
			payload: `{"title":"Blender","class":"blender","initialClass":"Blender","pid":9001}`,
			want:    "blender",
		},
		{
			name:    "initialClass fallback",
			payload: `{"title":"FreeCAD","class":"","initialClass":"org.freecad.FreeCAD","pid":9002}`,
			want:    "org.freecad.FreeCAD",
		},
		{
			name:    "missing class fails closed",
			payload: `{"title":"Empty","class":" ","initialClass":"","pid":9003}`,
			wantErr: errWindowIdentityUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runWindowCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name != cmdHyprCtl || len(args) != 2 || args[0] != argActiveWindow || args[1] != argJSON {
					t.Fatalf("unexpected hyprctl call: %s %v", name, args)
				}
				return []byte(tc.payload), nil
			}
			got, err := getHyprlandActiveWindowIdentity()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || got.AppID != "" {
					t.Fatalf("getHyprlandActiveWindowIdentity() = %+v, %v; want %v", got, err, tc.wantErr)
				}
				return
			}
			if err != nil || got.AppID != tc.want {
				t.Fatalf("getHyprlandActiveWindowIdentity() = %+v, %v; want app_id %q, nil", got, err, tc.want)
			}
		})
	}
}

func TestActiveAppIDWaylandOnlySessionsAndUnsupportedCompositors(t *testing.T) {
	if runtime.GOOS != "linux" {
		if appID, err := GetActiveAppIDE(); !errors.Is(err, ErrNotSupported) || appID != "" {
			t.Fatalf("GetActiveAppIDE() on %s = %q, %v; want ErrNotSupported", runtime.GOOS, appID, err)
		}
		return
	}

	tmp := t.TempDir()
	writeFakeExecutable(t, tmp, cmdSwayMsg)
	writeFakeExecutable(t, tmp, cmdHyprCtl)
	t.Setenv(testEnvPath, tmp)

	old := runWindowCommand
	t.Cleanup(func() { runWindowCommand = old })

	t.Run("wayland-only sway works without DISPLAY", func(t *testing.T) {
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "/tmp/fake-sway.sock")
		t.Setenv(envHyprlandSignature, "")
		t.Setenv(envDesktop, "sway")
		t.Setenv(envSessionDesktop, "")
		runWindowCommand = func(_ context.Context, name string, _ ...string) ([]byte, error) {
			if name != cmdSwayMsg {
				t.Fatalf("unexpected command %q", name)
			}
			return []byte(`{"type":"root","nodes":[{"type":"con","focused":true,"pid":77,"name":"Part1.FCStd","app_id":"org.freecad.FreeCAD"}]}`), nil
		}
		appID, err := GetActiveAppIDE()
		if err != nil || appID != "org.freecad.FreeCAD" {
			t.Fatalf("GetActiveAppIDE() = %q, %v; want org.freecad.FreeCAD", appID, err)
		}
		title, err := GetTitleE()
		if err != nil || title != "Part1.FCStd" {
			t.Fatalf("GetTitleE() = %q, %v; want Part1.FCStd", title, err)
		}
		pid, err := GetPidE()
		if err != nil || pid != 77 {
			t.Fatalf("GetPidE() = %d, %v; want 77", pid, err)
		}
	})

	t.Run("wayland-only hyprland works without DISPLAY", func(t *testing.T) {
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "")
		t.Setenv(envHyprlandSignature, "fake-sig")
		t.Setenv(envDesktop, "Hyprland")
		t.Setenv(envSessionDesktop, "")
		runWindowCommand = func(_ context.Context, name string, _ ...string) ([]byte, error) {
			if name != cmdHyprCtl {
				t.Fatalf("unexpected command %q", name)
			}
			return []byte(`{"title":"Scene - Blender","class":"blender","pid":88}`), nil
		}
		appID, err := GetActiveAppIDE()
		if err != nil || appID != "blender" {
			t.Fatalf("GetActiveAppIDE() = %q, %v; want blender", appID, err)
		}
		title, err := GetTitleE()
		if err != nil || title != "Scene - Blender" {
			t.Fatalf("GetTitleE() = %q, %v; want Scene - Blender", title, err)
		}
	})

	for _, tc := range []struct {
		name    string
		desktop string
	}{
		{name: "gnome", desktop: "GNOME"},
		{name: "kde", desktop: "KDE"},
		{name: "wlroots-generic", desktop: "wayfire"},
		{name: "unknown", desktop: ""},
	} {
		t.Run("unsupported wayland compositor "+tc.name, func(t *testing.T) {
			t.Setenv(envWaylandDisplay, "wayland-1")
			t.Setenv(envDisplay, "")
			t.Setenv(envSwaySock, "")
			t.Setenv(envHyprlandSignature, "")
			t.Setenv(envDesktop, tc.desktop)
			t.Setenv(envSessionDesktop, "")
			if appID, err := GetActiveAppIDE(); !errors.Is(err, ErrNotSupported) || appID != "" {
				t.Fatalf("GetActiveAppIDE() on %s = %q, %v; want ErrNotSupported", tc.name, appID, err)
			}
		})
	}

	t.Run("missing swaymsg returns ErrNotSupported", func(t *testing.T) {
		t.Setenv(testEnvPath, t.TempDir())
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "/tmp/fake-sway.sock")
		t.Setenv(envHyprlandSignature, "")
		if appID, err := GetActiveAppIDE(); !errors.Is(err, ErrNotSupported) || appID != "" {
			t.Fatalf("GetActiveAppIDE() without swaymsg = %q, %v; want ErrNotSupported", appID, err)
		}
	})

	t.Run("missing hyprctl returns ErrNotSupported", func(t *testing.T) {
		t.Setenv(testEnvPath, t.TempDir())
		t.Setenv(envWaylandDisplay, "wayland-1")
		t.Setenv(envDisplay, "")
		t.Setenv(envSwaySock, "")
		t.Setenv(envHyprlandSignature, "fake-sig")
		if appID, err := GetActiveAppIDE(); !errors.Is(err, ErrNotSupported) || appID != "" {
			t.Fatalf("GetActiveAppIDE() without hyprctl = %q, %v; want ErrNotSupported", appID, err)
		}
	})
}
