package agent

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
)

func appFocusKeyChordPolicy(windows ...WindowTarget) Policy {
	policy := extendedActionPolicy(OperationKeyChord)
	policy.AllowedWindows = windows
	policy.AllowUnscopedFocus = false
	return policy
}

func TestWindowTargetBackwardsCompatibilityAndValidation(t *testing.T) {
	t.Run("legacy JSON unmarshals and validates as exact numeric target", func(t *testing.T) {
		raw := `{
			"allowed_operations": ["keyboard.chord"],
			"allowed_keys": ["c"],
			"allowed_modifiers": ["control"],
			"allowed_windows": [{"target": 42, "kind": "process", "expected_title": "fixture"}],
			"max_actions": 5,
			"max_chord_keys": 2,
			"min_action_interval_ms": 1,
			"session_timeout_ms": 10000
		}`
		var policy Policy
		if err := json.Unmarshal([]byte(raw), &policy); err != nil {
			t.Fatalf("unmarshal legacy policy: %v", err)
		}
		prepared, err := preparePolicy(policy)
		if err != nil {
			t.Fatalf("preparePolicy legacy policy: %v", err)
		}
		if prepared.AllowUnscopedFocus {
			t.Fatal("allow_unscoped_focus should default to false")
		}
		target := prepared.allowWindow[windowTargetIdentity{target: 42, kind: WindowTargetProcess}]
		if target.TitleMatch != WindowTitleMatchExact {
			t.Fatalf("legacy TitleMatch = %q, want exact", target.TitleMatch)
		}
	})

	t.Run("app_id JSON accepts omitted or explicit app kind and optional title", func(t *testing.T) {
		raw := `{
			"allowed_operations": ["keyboard.chord"],
			"allowed_keys": ["s"],
			"allowed_modifiers": ["control"],
			"allowed_windows": [
				{"app_id": "blender"},
				{"kind": "app", "app_id": "org.freecad.FreeCAD", "expected_title": "FreeCAD", "title_match": "contains"},
				{"app_id": "org.freecad.FreeCAD", "expected_title": "model.FCStd", "title_match": "prefix"}
			],
			"max_actions": 5,
			"max_chord_keys": 2,
			"min_action_interval_ms": 1,
			"session_timeout_ms": 10000
		}`
		var policy Policy
		if err := json.Unmarshal([]byte(raw), &policy); err != nil {
			t.Fatalf("unmarshal app_id policy: %v", err)
		}
		prepared, err := preparePolicy(policy)
		if err != nil {
			t.Fatalf("preparePolicy app_id policy: %v", err)
		}
		if len(prepared.allowAppWindow) != 3 {
			t.Fatalf("allowAppWindow count = %d, want 3", len(prepared.allowAppWindow))
		}
		if prepared.allowAppWindow[0].Kind != WindowTargetApp || prepared.allowAppWindow[0].TitleMatch != "" {
			t.Fatalf("normalized untitled matcher = %+v", prepared.allowAppWindow[0])
		}
		if prepared.allowAppWindow[1].TitleMatch != WindowTitleMatchContains {
			t.Fatalf("contains matcher = %+v", prepared.allowAppWindow[1])
		}
		if prepared.allowAppWindow[2].TitleMatch != WindowTitleMatchPrefix {
			t.Fatalf("prefix matcher = %+v", prepared.allowAppWindow[2])
		}
	})

	invalidCases := []struct {
		name   string
		mutate func(*Policy)
	}{
		{
			name: "empty window target",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{}}
			},
		},
		{
			name: "negative numeric target",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Target: -1, Kind: WindowTargetProcess, ExpectedTitle: "x"}}
			},
		},
		{
			name: "ambiguous target and app_id",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Target: 42, Kind: WindowTargetProcess, AppID: "blender", ExpectedTitle: "Blender"}}
			},
		},
		{
			name: "kind app without app_id",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Kind: WindowTargetApp, ExpectedTitle: "Blender"}}
			},
		},
		{
			name: "app_id with process kind",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Kind: WindowTargetProcess, AppID: "blender"}}
			},
		},
		{
			name: "app_id with surrounding whitespace",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{AppID: " blender "}}
			},
		},
		{
			name: "app_id with control char",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{AppID: "blender\n"}}
			},
		},
		{
			name: "app_id exceeds rune bound",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{AppID: strings.Repeat("a", maxAgentAppIDRunes+1)}}
			},
		},
		{
			name: "title_match without expected_title",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{AppID: "blender", TitleMatch: WindowTitleMatchPrefix}}
			},
		},
		{
			name: "unsupported regex title_match",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{AppID: "blender", ExpectedTitle: ".*", TitleMatch: "regex"}}
			},
		},
		{
			name: "duplicate app_id matcher",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{
					{AppID: "blender", ExpectedTitle: "Scene", TitleMatch: WindowTitleMatchExact},
					{Kind: WindowTargetApp, AppID: "blender", ExpectedTitle: "Scene"},
				}
			},
		},
		{
			name: "allow_unscoped_focus combined with app_id matcher",
			mutate: func(p *Policy) {
				p.AllowUnscopedFocus = true
				p.AllowedWindows = []WindowTarget{{AppID: "blender"}}
			},
		},
		{
			name: "keyboard.chord with no focus scope",
			mutate: func(p *Policy) {
				p.AllowedWindows = nil
				p.AllowUnscopedFocus = false
			},
		},
		{
			name: "keyboard.chord with only handle target and no unscoped opt-in",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Target: 42, Kind: WindowTargetHandle, ExpectedTitle: "fixture"}}
				p.AllowUnscopedFocus = false
			},
		},
		{
			name: "too many allowed windows",
			mutate: func(p *Policy) {
				windows := make([]WindowTarget, maxAgentAllowedWindows+1)
				for i := range windows {
					windows[i] = WindowTarget{AppID: "app-" + strings.Repeat("x", 1) + string(rune('a'+(i%26))) + "-" + string(rune('0'+(i/26)))}
				}
				p.AllowedWindows = windows
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			policy := extendedActionPolicy(OperationKeyChord)
			tc.mutate(&policy)
			if _, err := preparePolicy(policy); err == nil {
				t.Fatalf("preparePolicy unexpectedly accepted %s: %+v", tc.name, policy)
			}
		})
	}
}

func TestAppIdentityFocusGateMatchesAndFailsClosed(t *testing.T) {
	swayCaps := availableCapabilities()
	swayCaps.Runtime.GOOS = goOSLinux
	swayCaps.Runtime.DisplayServer = robotgo.DisplayServerWayland
	swayCaps.Window.Backend = agentWindowBackendSway
	swayCaps.Window.Available = true

	t.Run("app_id only succeeds with empty title and rejects mismatched app", func(t *testing.T) {
		driver := &fakeDriver{
			activeAppID: "blender",
			activeTitle: "",
		}
		policy, err := preparePolicy(appFocusKeyChordPolicy(WindowTarget{AppID: "blender"}))
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayCaps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		now := time.Unix(100, 0)
		session.now = func() time.Time { return now }

		result, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord, Confirmed: true,
			KeyChord: &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}},
		})
		if err != nil || result.Status != ActionSucceeded {
			t.Fatalf("app_id-only chord = %+v, %v", result, err)
		}

		now = now.Add(time.Second)
		driver.activeAppID = "org.mozilla.firefox"
		result, err = session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord, Confirmed: true,
			KeyChord: &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorStaleTarget || result.Status != ActionFailed {
			t.Fatalf("mismatched app_id chord = %+v, %v", result, err)
		}
	})

	t.Run("app_id with exact, prefix, and contains title match modes", func(t *testing.T) {
		cases := []struct {
			name        string
			target      WindowTarget
			liveAppID   string
			liveTitle   string
			wantSuccess bool
		}{
			{
				name:        "prefix matches dirty filename",
				target:      WindowTarget{AppID: "org.freecad.FreeCAD", ExpectedTitle: "model.FCStd", TitleMatch: WindowTitleMatchPrefix},
				liveAppID:   "org.freecad.FreeCAD",
				liveTitle:   "model.FCStd* - FreeCAD",
				wantSuccess: true,
			},
			{
				name:        "contains matches dynamic tab title",
				target:      WindowTarget{AppID: "org.freecad.FreeCAD", ExpectedTitle: "FreeCAD", TitleMatch: WindowTitleMatchContains},
				liveAppID:   "org.freecad.FreeCAD",
				liveTitle:   "model.FCStd* - FreeCAD 1.0",
				wantSuccess: true,
			},
			{
				name:        "exact rejects suffix drift",
				target:      WindowTarget{AppID: "org.freecad.FreeCAD", ExpectedTitle: "model.FCStd", TitleMatch: WindowTitleMatchExact},
				liveAppID:   "org.freecad.FreeCAD",
				liveTitle:   "model.FCStd*",
				wantSuccess: false,
			},
			{
				name:        "wrong app_id fails closed even when title matches",
				target:      WindowTarget{AppID: "org.freecad.FreeCAD", ExpectedTitle: "FreeCAD", TitleMatch: WindowTitleMatchContains},
				liveAppID:   "org.mozilla.firefox",
				liveTitle:   "FreeCAD documentation - Mozilla Firefox",
				wantSuccess: false,
			},
			{
				name:        "prefix mismatch fails closed",
				target:      WindowTarget{AppID: "org.freecad.FreeCAD", ExpectedTitle: "model.FCStd", TitleMatch: WindowTitleMatchPrefix},
				liveAppID:   "org.freecad.FreeCAD",
				liveTitle:   "other.FCStd - FreeCAD",
				wantSuccess: false,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				driver := &fakeDriver{activeAppID: tc.liveAppID, activeTitle: tc.liveTitle}
				policy, err := preparePolicy(appFocusKeyChordPolicy(tc.target))
				if err != nil {
					t.Fatal(err)
				}
				session, err := newSession(policy, driver, swayCaps)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = session.Close() })

				result, execErr := session.Execute(t.Context(), ActionRequest{
					Operation: OperationKeyChord, Confirmed: true,
					KeyChord: &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}},
				})
				if tc.wantSuccess {
					if execErr != nil || result.Status != ActionSucceeded {
						t.Fatalf("result = %+v, %v; want success", result, execErr)
					}
					return
				}
				var actionErr *ActionError
				if !errors.As(execErr, &actionErr) || actionErr.Code != ErrorStaleTarget || result.Status != ActionFailed {
					t.Fatalf("result = %+v, %v; want stale-target failure", result, execErr)
				}
				for _, call := range driver.recordedCalls() {
					if call.operation == OperationKeyChord && call.text == "" {
						t.Fatalf("mismatched focus injected key input: %+v", driver.recordedCalls())
					}
				}
			})
		}
	})

	t.Run("focus switch during precondition recapture before final pre-dispatch verification blocks input", func(t *testing.T) {
		driver := &fakeDriver{
			activeAppIDs: []string{"blender", "org.mozilla.firefox"},
		}
		policyInput := appFocusKeyChordPolicy(WindowTarget{AppID: "blender"})
		policyInput.AllowedOperations = append(policyInput.AllowedOperations, OperationObserve)
		policyInput.AllowedDisplayIDs = []int{0}
		policyInput.MaxObservations = 4
		policyInput.MaxCapturePixels = 100 * 100
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayCaps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		obs, err := session.Observe(t.Context(), ObserveRequest{
			Capture: &CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 10, Height: 10},
		})
		if err != nil {
			t.Fatalf("Observe() error = %v", err)
		}

		result, execErr := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationKeyChord,
			Confirmed:    true,
			Precondition: &ObservationPrecondition{ObservationID: obs.ObservationID},
			KeyChord:     &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}},
		})
		var actionErr *ActionError
		if !errors.As(execErr, &actionErr) || actionErr.Code != ErrorStaleTarget || result.Status != ActionFailed {
			t.Fatalf("focus-race result = %+v, %v", result, execErr)
		}
		for _, call := range driver.recordedCalls() {
			if call.operation == OperationKeyChord && call.text == "" {
				t.Fatalf("focus race injected key input: %+v", driver.recordedCalls())
			}
		}
	})

	t.Run("deduplicates focus check when no precondition recapture runs", func(t *testing.T) {
		driver := &fakeDriver{activeAppID: "blender", activeTitle: "Scene - Blender"}
		policyInput := holdLeasePolicy(WindowTarget{AppID: "blender"})
		policyInput.AllowedOperations = append(policyInput.AllowedOperations, OperationKeyChord, OperationObserve)
		policyInput.MaxCapturePixels = 100 * 100
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		now := time.Unix(500, 0)
		session.now = func() time.Time { return now }

		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord, Confirmed: true,
			KeyChord: &KeyChordAction{Key: "c"},
		}); err != nil {
			t.Fatalf("KeyChord() error = %v", err)
		}
		if got := driver.activeAppIDCalls; got != 1 {
			t.Fatalf("KeyChord without precondition ActiveWindowIdentity calls = %d, want 1", got)
		}

		now = now.Add(time.Second)
		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationMoveRelative, Confirmed: true,
			MoveRelative: &MoveRelativeAction{DX: 10, DY: -5},
		}); err != nil {
			t.Fatalf("MoveRelative() error = %v", err)
		}
		if got := driver.activeAppIDCalls; got != 2 {
			t.Fatalf("MoveRelative without precondition total ActiveWindowIdentity calls = %d, want 2", got)
		}

		now = now.Add(time.Second)
		holdRes, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationHoldAcquire, Confirmed: true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetKey, Key: "space", DurationMillis: 1_000},
		})
		if err != nil {
			t.Fatalf("HoldAcquire() error = %v", err)
		}
		if got := driver.activeAppIDCalls; got != 3 {
			t.Fatalf("HoldAcquire without precondition total ActiveWindowIdentity calls = %d, want 3", got)
		}
		_, _ = session.Execute(t.Context(), ActionRequest{
			Operation: OperationHoldRelease, HoldRelease: &HoldReleaseAction{HoldID: holdRes.Hold.HoldID},
		})

		obs, err := session.Observe(t.Context(), ObserveRequest{
			Capture: &CaptureRegion{DisplayID: 0, X: 0, Y: 0, Width: 10, Height: 10},
		})
		if err != nil {
			t.Fatalf("Observe() error = %v", err)
		}
		now = now.Add(time.Second)
		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationKeyChord,
			Confirmed:    true,
			Precondition: &ObservationPrecondition{ObservationID: obs.ObservationID},
			KeyChord:     &KeyChordAction{Key: "c"},
		}); err != nil {
			t.Fatalf("KeyChord with precondition error = %v", err)
		}
		if got := driver.activeAppIDCalls; got != 5 {
			t.Fatalf("KeyChord with precondition total ActiveWindowIdentity calls = %d, want 5 (+2: preflight + pre-dispatch)", got)
		}
	})
}

func TestAllowUnscopedFocusDefaultDenyAndExplicitOptIn(t *testing.T) {
	t.Run("default deny rejects target_pid 0 when only numeric target is allowed", func(t *testing.T) {
		driver := &fakeDriver{}
		session := newTestSession(t, extendedActionPolicy(OperationKeyChord), driver)
		result, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord, Confirmed: true,
			KeyChord: &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}, TargetPID: 0},
		})
		if !errors.Is(err, ErrPolicyDenied) || result.Status != ActionFailed {
			t.Fatalf("default-deny unscoped chord = %+v, %v", result, err)
		}
		if driver.callCount() != 0 {
			t.Fatalf("denied unscoped chord reached driver: %+v", driver.recordedCalls())
		}
	})

	t.Run("opt-in succeeds without target_pid even on compositors without active-window queries", func(t *testing.T) {
		for _, tc := range []struct {
			name          string
			goos          string
			displayServer robotgo.DisplayServer
			windowBackend string
			windowAvail   bool
		}{
			{name: "wayland-gnome", goos: goOSLinux, displayServer: robotgo.DisplayServerWayland, windowBackend: "wayland-core/gnome", windowAvail: false},
			{name: "wayland-kde", goos: goOSLinux, displayServer: robotgo.DisplayServerWayland, windowBackend: "wayland-core/kde", windowAvail: false},
			{name: "wayland-wlroots-generic", goos: goOSLinux, displayServer: robotgo.DisplayServerWayland, windowBackend: "wlroots-generic", windowAvail: false},
			{name: "wayland-sway", goos: goOSLinux, displayServer: robotgo.DisplayServerWayland, windowBackend: agentWindowBackendSway, windowAvail: true},
			{name: "x11", goos: goOSLinux, displayServer: robotgo.DisplayServerX11, windowBackend: "x11", windowAvail: true},
			{name: "windows", goos: "windows", windowBackend: "native", windowAvail: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				driver := &fakeDriver{
					activeAppIDErr: robotgo.ErrNotSupported,
				}
				policyInput := extendedActionPolicy(OperationKeyChord)
				policyInput.AllowedWindows = nil
				policyInput.AllowUnscopedFocus = true
				policy, err := preparePolicy(policyInput)
				if err != nil {
					t.Fatal(err)
				}
				caps := availableCapabilities()
				caps.Runtime.GOOS = tc.goos
				caps.Runtime.DisplayServer = tc.displayServer
				caps.Window.Backend = tc.windowBackend
				caps.Window.Available = tc.windowAvail

				session, err := newSession(policy, driver, caps)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = session.Close() })

				capability, ok := session.capability(OperationKeyChord)
				if !ok || !capability.Available || !capability.UnscopedFocusAllowed ||
					!slices.Contains(capability.FocusScopeModes, FocusScopeUnscoped) {
					t.Fatalf("unscoped keyChord capability on %s = %+v", tc.name, capability)
				}

				result, execErr := session.Execute(t.Context(), ActionRequest{
					Operation: OperationKeyChord, Confirmed: true,
					KeyChord: &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierControl}},
				})
				if execErr != nil || result.Status != ActionSucceeded {
					t.Fatalf("unscoped chord on %s = %+v, %v", tc.name, result, execErr)
				}
				calls := driver.recordedCalls()
				if len(calls) != 2 || !calls[0].down || calls[1].down || calls[0].target != 0 {
					t.Fatalf("unscoped chord calls on %s = %+v", tc.name, calls)
				}
			})
		}
	})

	t.Run("opt-in still rejects explicit unauthorized target_pid", func(t *testing.T) {
		policyInput := extendedActionPolicy(OperationKeyChord)
		policyInput.AllowedWindows = nil
		policyInput.AllowUnscopedFocus = true
		driver := &fakeDriver{}
		session := newTestSession(t, policyInput, driver)

		_, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord, Confirmed: true,
			KeyChord: &KeyChordAction{Key: "c", TargetPID: 999},
		})
		if !errors.Is(err, ErrPolicyDenied) {
			t.Fatalf("explicit unauthorized TargetPID error = %v, want ErrPolicyDenied", err)
		}
		if driver.callCount() != 0 {
			t.Fatalf("unauthorized explicit PID reached driver: %+v", driver.recordedCalls())
		}
	})
}

func TestFocusGateCatalogCapabilitiesByCompositor(t *testing.T) {
	appPolicy, err := preparePolicy(appFocusKeyChordPolicy(WindowTarget{AppID: "blender"}))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name          string
		goos          string
		displayServer robotgo.DisplayServer
		windowBackend string
		windowAvail   bool
		wantAvail     bool
		wantModes     []FocusScopeMode
	}{
		{
			name: "sway supports app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: agentWindowBackendSway, windowAvail: true,
			wantAvail: true, wantModes: []FocusScopeMode{FocusScopeAppID},
		},
		{
			name: "hyprland supports app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: agentWindowBackendHyprland, windowAvail: true,
			wantAvail: true, wantModes: []FocusScopeMode{FocusScopeAppID},
		},
		{
			name: "x11 supports app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerX11,
			windowBackend: "x11", windowAvail: true,
			wantAvail: true, wantModes: []FocusScopeMode{FocusScopeAppID},
		},
		{
			name: "pure-go x11 supports app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerX11,
			windowBackend: agentInputPureGoX11, windowAvail: true,
			wantAvail: true, wantModes: []FocusScopeMode{FocusScopeAppID},
		},
		{
			name: "gnome unsupported for app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: "wayland-core/gnome", windowAvail: false,
			wantAvail: false,
		},
		{
			name: "kde unsupported for app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: "wayland-core/kde", windowAvail: false,
			wantAvail: false,
		},
		{
			name: "wlroots-generic unsupported for app-id",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: "wlroots-generic", windowAvail: true,
			wantAvail: false,
		},
		{
			name: "sway without swaymsg unavailable",
			goos: goOSLinux, displayServer: robotgo.DisplayServerWayland,
			windowBackend: agentWindowBackendSway, windowAvail: false,
			wantAvail: false,
		},
		{
			name: "darwin unsupported for app-id only",
			goos: "darwin", windowBackend: "native", windowAvail: true,
			wantAvail: false,
		},
		{
			name: "windows unsupported for app-id only",
			goos: "windows", windowBackend: "native", windowAvail: true,
			wantAvail: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := availableCapabilities()
			caps.Runtime.GOOS = tc.goos
			caps.Runtime.DisplayServer = tc.displayServer
			caps.Window.Backend = tc.windowBackend
			caps.Window.Available = tc.windowAvail

			catalog := buildCatalog(appPolicy, caps)
			if catalog.SchemaVersion != CatalogSchemaVersion {
				t.Fatalf("catalog SchemaVersion = %q, want %q", catalog.SchemaVersion, CatalogSchemaVersion)
			}
			var chordCap OperationCapability
			for _, op := range catalog.Operations {
				if op.Operation == OperationKeyChord {
					chordCap = op
					break
				}
			}
			if chordCap.Available != tc.wantAvail {
				t.Fatalf("Available = %v, want %v (cap=%+v)", chordCap.Available, tc.wantAvail, chordCap)
			}
			if !slices.Equal(chordCap.FocusScopeModes, tc.wantModes) {
				t.Fatalf("FocusScopeModes = %v, want %v", chordCap.FocusScopeModes, tc.wantModes)
			}
			if !slices.Equal(chordCap.WindowTitleMatchModes, allWindowTitleMatchModes) {
				t.Fatalf("WindowTitleMatchModes = %v, want %v", chordCap.WindowTitleMatchModes, allWindowTitleMatchModes)
			}
			if !tc.wantAvail && chordCap.UnavailableCode != ErrorUnsupported {
				t.Fatalf("UnavailableCode = %q, want %q", chordCap.UnavailableCode, ErrorUnsupported)
			}
		})
	}
}

func TestWindowActivationSupportsPrefixAndContainsTitleMatch(t *testing.T) {
	policy := extendedActionPolicy(OperationActivate)
	policy.AllowedWindows = []WindowTarget{{
		Target: 42, Kind: WindowTargetProcess,
		ExpectedTitle: "model.FCStd", TitleMatch: WindowTitleMatchPrefix,
	}}
	driver := &fakeDriver{windowTitle: "model.FCStd* - FreeCAD", resolvedHandle: 77}
	session := newTestSession(t, policy, driver)
	now := time.Unix(200, 0)
	session.now = func() time.Time { return now }

	result, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationActivate, Confirmed: true,
		Activate: &ActivateWindowAction{Target: 42, Kind: WindowTargetProcess},
	})
	if err != nil || result.Status != ActionSucceeded {
		t.Fatalf("prefix activation result = %+v, %v", result, err)
	}

	now = now.Add(time.Second)
	driver.windowTitle = "different.FCStd - FreeCAD"
	result, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationActivate, Confirmed: true,
		Activate: &ActivateWindowAction{Target: 42, Kind: WindowTargetProcess},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorStaleTarget || result.Status != ActionFailed {
		t.Fatalf("mismatched prefix activation = %+v, %v", result, err)
	}
}

func TestCatalogClonesFocusScopeAndTitleMatchModes(t *testing.T) {
	policy := extendedActionPolicy(OperationKeyChord)
	session := newTestSession(t, policy, &fakeDriver{})
	catalog := session.Catalog()
	for i := range catalog.Operations {
		if catalog.Operations[i].Operation == OperationKeyChord {
			catalog.Operations[i].FocusScopeModes[0] = FocusScopeUnscoped
			catalog.Operations[i].WindowTitleMatchModes[0] = WindowTitleMatchContains
		}
	}
	unchanged, _ := session.capability(OperationKeyChord)
	if unchanged.FocusScopeModes[0] != FocusScopeProcess ||
		unchanged.WindowTitleMatchModes[0] != WindowTitleMatchExact {
		t.Fatalf("catalog clone leaked mutable focus slices: %+v", unchanged)
	}
}

func TestResolveUITargetRejectsNonExactNumericWindowPolicy(t *testing.T) {
	policy := semanticResolverPolicy()
	policy.AllowedWindows = []WindowTarget{
		{Target: 42, Kind: WindowTargetProcess, ExpectedTitle: "fixture"},
		{Target: 43, Kind: WindowTargetProcess, ExpectedTitle: "model", TitleMatch: WindowTitleMatchPrefix},
	}
	session, _, observation := inspectResolverFixture(t, policy, resolverSnapshot())

	_, err := session.ResolveUITarget(t.Context(), ResolveUIRequest{
		ObservationID: observation.ObservationID,
		Target: TargetSpec{
			SchemaVersion: TargetSpecSchemaVersion,
			Window:        TargetWindowSpec{Target: 43, Kind: WindowTargetProcess, ExpectedTitle: "model"},
			Role:          UIRoleButton,
			Name:          "Save",
		},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
		t.Fatalf("ResolveUITarget on prefix window error = %v, want ErrorPolicyDenied", err)
	}
}

func TestDiscoverySessionReportsLinuxFocusGatedOperationsAsAvailable(t *testing.T) {
	discoveryPolicy, err := preparePolicy(Policy{
		AllowedOperations: []Operation{OperationObserve},
		MaxObservations:   1,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name          string
		displayServer robotgo.DisplayServer
		mouseBackend  string
		windowBackend string
	}{
		{name: "sway", displayServer: robotgo.DisplayServerWayland, mouseBackend: agentMouseBackendWaylandVirtualPointer, windowBackend: agentWindowBackendSway},
		{name: "hyprland", displayServer: robotgo.DisplayServerWayland, mouseBackend: agentMouseBackendWaylandVirtualPointer, windowBackend: agentWindowBackendHyprland},
		{name: "x11", displayServer: robotgo.DisplayServerX11, mouseBackend: agentMouseBackendX11, windowBackend: "x11"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caps := availableCapabilities()
			caps.Runtime.GOOS = goOSLinux
			caps.Runtime.DisplayServer = tc.displayServer
			caps.Mouse.Backend = tc.mouseBackend
			caps.Window.Backend = tc.windowBackend
			caps.Window.Available = true

			session, err := newSession(discoveryPolicy, &fakeDriver{}, caps)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = session.Close() })

			for _, op := range []Operation{OperationKeyChord, OperationMoveRelative} {
				capEntry, ok := session.capability(op)
				if !ok {
					t.Fatalf("catalog missing %s", op)
				}
				if !capEntry.Available || capEntry.PolicyAllowed ||
					!slices.Equal(capEntry.FocusScopeModes, []FocusScopeMode{FocusScopeAppID}) {
					t.Fatalf("%s discovery capability on %s = %+v, want Available=true PolicyAllowed=false FocusScopeModes=[app-id]", op, tc.name, capEntry)
				}
			}
		})
	}
}
