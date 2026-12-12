package agent

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	robotgo "go.izoone.com/robotgo"
)

func moveRelativePolicy(windows ...WindowTarget) Policy {
	policy := extendedActionPolicy(OperationMoveRelative)
	policy.AllowedWindows = windows
	policy.AllowUnscopedFocus = false
	policy.MaxRelativeDistance = 1000
	policy.MaxRelativeSteps = 60
	policy.MaxRelativeDurationMillis = 2_000
	return policy
}

func swayWaylandCapabilities() robotgo.RuntimeCapabilities {
	caps := availableCapabilities()
	caps.Runtime.GOOS = goOSLinux
	caps.Runtime.DisplayServer = robotgo.DisplayServerWayland
	caps.Capture.Backend = robotgo.FeatureBackendWaylandScreencopy
	caps.Mouse.Backend = agentMouseBackendWaylandVirtualPointer
	caps.Window.Backend = agentWindowBackendSway
	caps.Window.Available = true
	return caps
}

func moveRelativeCalls(driver *fakeDriver) []driverCall {
	driver.mu.Lock()
	defer driver.mu.Unlock()
	var out []driverCall
	for _, call := range driver.calls {
		if call.operation == OperationMoveRelative {
			out = append(out, call)
		}
	}
	return out
}

func TestMoveRelativePolicyValidationAndHardCaps(t *testing.T) {
	t.Run("accepts valid app-identity and unscoped policies from strict JSON", func(t *testing.T) {
		raw := `{
			"allowed_operations": ["pointer.move-relative"],
			"allowed_windows": [{"kind": "app", "app_id": "blender", "expected_title": "Blender", "title_match": "contains"}],
			"max_actions": 10,
			"max_relative_distance": 1200,
			"max_relative_steps": 60,
			"max_relative_duration_ms": 2000,
			"min_action_interval_ms": 10,
			"session_timeout_ms": 30000
		}`
		var policy Policy
		if err := json.Unmarshal([]byte(raw), &policy); err != nil {
			t.Fatalf("unmarshal policy: %v", err)
		}
		if err := ValidatePolicy(policy); err != nil {
			t.Fatalf("ValidatePolicy(app-id) = %v", err)
		}

		unscoped := moveRelativePolicy()
		unscoped.AllowUnscopedFocus = true
		if err := ValidatePolicy(unscoped); err != nil {
			t.Fatalf("ValidatePolicy(unscoped) = %v", err)
		}
	})

	invalidCases := []struct {
		name   string
		mutate func(*Policy)
	}{
		{
			name: "missing focus scope (default deny)",
			mutate: func(p *Policy) {
				p.AllowedWindows = nil
				p.AllowUnscopedFocus = false
			},
		},
		{
			name: "numeric process window only without app_id or allow_unscoped_focus",
			mutate: func(p *Policy) {
				p.AllowedWindows = []WindowTarget{{Target: 42, Kind: WindowTargetProcess, ExpectedTitle: "Blender"}}
				p.AllowUnscopedFocus = false
			},
		},
		{
			name:   "zero max_relative_distance",
			mutate: func(p *Policy) { p.MaxRelativeDistance = 0 },
		},
		{
			name:   "max_relative_distance exceeds hard cap",
			mutate: func(p *Policy) { p.MaxRelativeDistance = maxAgentRelativeDistance + 1 },
		},
		{
			name:   "zero max_relative_steps",
			mutate: func(p *Policy) { p.MaxRelativeSteps = 0 },
		},
		{
			name:   "max_relative_steps exceeds hard cap",
			mutate: func(p *Policy) { p.MaxRelativeSteps = maxAgentRelativeSteps + 1 },
		},
		{
			name:   "zero max_relative_duration_ms",
			mutate: func(p *Policy) { p.MaxRelativeDurationMillis = 0 },
		},
		{
			name:   "negative max_relative_duration_ms",
			mutate: func(p *Policy) { p.MaxRelativeDurationMillis = -1 },
		},
		{
			name:   "max_relative_duration_ms exceeds hard cap",
			mutate: func(p *Policy) { p.MaxRelativeDurationMillis = maxAgentRelativeDurationMS + 1 },
		},
		{
			name:   "missing action interval",
			mutate: func(p *Policy) { p.MinActionIntervalMillis = 0 },
		},
		{
			name:   "missing session timeout",
			mutate: func(p *Policy) { p.SessionTimeoutMillis = 0 },
		},
	}

	for _, tc := range invalidCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			policy := moveRelativePolicy(WindowTarget{AppID: "blender"})
			tc.mutate(&policy)
			if err := ValidatePolicy(policy); err == nil {
				t.Fatalf("ValidatePolicy unexpectedly accepted %s", tc.name)
			}
		})
	}
}

func TestMoveRelativeDirectAndInterpolatedExactDelta(t *testing.T) {
	t.Run("single-step direct delta", func(t *testing.T) {
		driver := &fakeDriver{activeAppID: "blender", activeTitle: "Scene.blend - Blender"}
		policy, err := preparePolicy(moveRelativePolicy(WindowTarget{
			AppID: "blender", ExpectedTitle: "Blender", TitleMatch: WindowTitleMatchContains,
		}))
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		result, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: 42, DY: -17},
		})
		if err != nil || result.Status != ActionSucceeded {
			t.Fatalf("direct move-relative = %+v, %v", result, err)
		}
		calls := moveRelativeCalls(driver)
		if len(calls) != 1 || calls[0].operation != OperationMoveRelative ||
			!calls[0].immediate || calls[0].deltaX != 42 || calls[0].deltaY != -17 {
			t.Fatalf("driver calls = %+v", calls)
		}
	})

	t.Run("stepped interpolation delivers exact total delta without drift", func(t *testing.T) {
		cases := []struct {
			name     string
			dx, dy   int
			steps    uint32
			duration int
		}{
			{name: "positive uneven", dx: 100, dy: 37, steps: 7},
			{name: "negative uneven", dx: -101, dy: -53, steps: 9},
			{name: "mixed sign prime", dx: -73, dy: 29, steps: 11},
			{name: "delta smaller than steps skips zero events", dx: 3, dy: -2, steps: 10},
			{name: "timed auto-steps when steps omitted", dx: 25, dy: -15, steps: 0, duration: 20},
			{name: "timed auto-steps capped by MaxRelativeSteps", dx: 300, dy: -150, steps: 0, duration: 15},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				driver := &fakeDriver{activeAppID: "blender"}
				policy, err := preparePolicy(moveRelativePolicy(WindowTarget{AppID: "blender"}))
				if err != nil {
					t.Fatal(err)
				}
				session, err := newSession(policy, driver, swayWaylandCapabilities())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = session.Close() })

				result, err := session.Execute(t.Context(), ActionRequest{
					Operation: OperationMoveRelative,
					Confirmed: true,
					MoveRelative: &MoveRelativeAction{
						DX: tc.dx, DY: tc.dy, Steps: tc.steps, DurationMillis: tc.duration,
					},
				})
				if err != nil || result.Status != ActionSucceeded {
					t.Fatalf("move-relative = %+v, %v", result, err)
				}
				calls := moveRelativeCalls(driver)
				if len(calls) == 0 {
					t.Fatal("expected at least one MoveRelativeImmediate call")
				}
				sumX, sumY := 0, 0
				for _, call := range calls {
					if call.operation != OperationMoveRelative || !call.immediate {
						t.Fatalf("unexpected call %+v", call)
					}
					if call.deltaX == 0 && call.deltaY == 0 {
						t.Fatalf("emitted zero-delta step in %+v", calls)
					}
					sumX += call.deltaX
					sumY += call.deltaY
				}
				if sumX != tc.dx || sumY != tc.dy {
					t.Fatalf("sum delta = (%d, %d), want (%d, %d); calls=%+v", sumX, sumY, tc.dx, tc.dy, calls)
				}
			})
		}
	})
}

func TestMoveRelativePolicyDenialsValidationAndFocusGate(t *testing.T) {
	driver := &fakeDriver{activeAppID: "blender", activeTitle: "Blender"}
	policy, err := preparePolicy(moveRelativePolicy(
		WindowTarget{AppID: "blender", ExpectedTitle: "Blender", TitleMatch: WindowTitleMatchContains},
		WindowTarget{AppID: "org.freecad.FreeCAD"},
	))
	if err != nil {
		t.Fatal(err)
	}
	policy.MaxRelativeDistance = 100
	policy.MaxRelativeSteps = 10
	policy.MaxRelativeDurationMillis = 500
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	now := time.Unix(100, 0)
	session.now = func() time.Time { return now }

	t.Run("requires confirmation", func(t *testing.T) {
		_, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			MoveRelative: &MoveRelativeAction{DX: 10, DY: 0},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
			t.Fatalf("unconfirmed error = %v, want policy-denied", err)
		}
	})

	t.Run("rejects zero delta, negative duration, and steps=1 with positive duration", func(t *testing.T) {
		for _, req := range []MoveRelativeAction{
			{DX: 0, DY: 0},
			{DX: 5, DY: 0, DurationMillis: -1},
			{DX: 5, DY: 0, Steps: 1, DurationMillis: 50},
			{DX: 5, DY: 0, TargetAppID: " blender "},
		} {
			_, err := session.Execute(t.Context(), ActionRequest{
				Operation: OperationMoveRelative, Confirmed: true, MoveRelative: &req,
			})
			var actionErr *ActionError
			if !errors.As(err, &actionErr) || actionErr.Code != ErrorInvalidInput {
				t.Fatalf("invalid req %+v error = %v, want invalid-input", req, err)
			}
		}
	})

	t.Run("enforces distance, step, duration, and overflow bounds", func(t *testing.T) {
		for _, req := range []MoveRelativeAction{
			{DX: 101, DY: 0},
			{DX: math.MinInt, DY: 0},
			{DX: 10, DY: 0, Steps: 11},
			{DX: 10, DY: 0, Steps: 2, DurationMillis: 501},
			{DX: 10, DY: 0, TargetAppID: "org.mozilla.firefox"},
		} {
			_, err := session.Execute(t.Context(), ActionRequest{
				Operation: OperationMoveRelative, Confirmed: true, MoveRelative: &req,
			})
			var actionErr *ActionError
			if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
				t.Fatalf("over-limit req %+v error = %v, want policy-denied", req, err)
			}
		}
	})

	t.Run("target_app_id narrows focus check and rejects wrong active app", func(t *testing.T) {
		// Active app is blender, requesting FreeCAD fails closed with stale-target.
		_, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: 10, DY: -5, TargetAppID: "org.freecad.FreeCAD"},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorStaleTarget {
			t.Fatalf("wrong active app error = %v, want stale-target", err)
		}

		// Requesting blender succeeds.
		result, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: 10, DY: -5, TargetAppID: "blender"},
		})
		if err != nil || result.Status != ActionSucceeded {
			t.Fatalf("matching target_app_id result = %+v, %v", result, err)
		}
	})

	t.Run("dry-run validates focus without dispatching", func(t *testing.T) {
		now = now.Add(time.Second)
		before := len(moveRelativeCalls(driver))
		result, err := session.DryRun(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: 15, DY: 10, Steps: 3},
		})
		if err != nil || result.Status != ActionPlanned {
			t.Fatalf("dry-run = %+v, %v", result, err)
		}
		if len(moveRelativeCalls(driver)) != before {
			t.Fatalf("dry-run dispatched driver calls")
		}
	})
}

func TestMoveRelativeUnscopedFocusAndUnsupportedBackends(t *testing.T) {
	t.Run("GNOME without allow_unscoped_focus reports unsupported", func(t *testing.T) {
		caps := availableCapabilities()
		caps.Runtime.GOOS = goOSLinux
		caps.Runtime.DisplayServer = robotgo.DisplayServerWayland
		caps.Mouse.Backend = agentMouseBackendPortalRemoteDesktop
		caps.Window.Backend = "wayland-gnome"
		caps.Window.Available = false

		policy, err := preparePolicy(moveRelativePolicy(WindowTarget{AppID: "blender"}))
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, &fakeDriver{}, caps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		capEntry, ok := session.capability(OperationMoveRelative)
		if !ok || capEntry.Available || capEntry.UnavailableCode != ErrorUnsupported {
			t.Fatalf("GNOME app-id move-relative capability = %+v", capEntry)
		}
		_, err = session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: 10, DY: 0},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorUnsupported {
			t.Fatalf("GNOME app-id move-relative error = %v, want unsupported", err)
		}
	})

	t.Run("GNOME with allow_unscoped_focus succeeds without active-window query", func(t *testing.T) {
		caps := availableCapabilities()
		caps.Runtime.GOOS = goOSLinux
		caps.Runtime.DisplayServer = robotgo.DisplayServerWayland
		caps.Mouse.Backend = agentMouseBackendPortalRemoteDesktop
		caps.Window.Backend = "wayland-gnome"
		caps.Window.Available = false

		policyInput := moveRelativePolicy()
		policyInput.AllowUnscopedFocus = true
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		driver := &fakeDriver{activeAppIDErr: robotgo.ErrNotSupported}
		session, err := newSession(policy, driver, caps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		capEntry, ok := session.capability(OperationMoveRelative)
		if !ok || !capEntry.Available || !capEntry.UnscopedFocusAllowed ||
			!slices.Equal(capEntry.FocusScopeModes, []FocusScopeMode{FocusScopeUnscoped}) ||
			capEntry.Risk != RiskElevatedMutation {
			t.Fatalf("GNOME unscoped move-relative capability = %+v", capEntry)
		}
		result, err := session.Execute(t.Context(), ActionRequest{
			Operation:    OperationMoveRelative,
			Confirmed:    true,
			MoveRelative: &MoveRelativeAction{DX: -12, DY: 8},
		})
		if err != nil || result.Status != ActionSucceeded {
			t.Fatalf("GNOME unscoped move-relative = %+v, %v", result, err)
		}
	})

	t.Run("driver returning ErrNotSupported or ErrInputNotApplied on step 1 fails without ActionUnverified", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			err      error
			wantCode ErrorCode
		}{
			{name: "ErrNotSupported", err: robotgo.ErrNotSupported, wantCode: ErrorUnsupported},
			{name: "ErrInputNotApplied", err: robotgo.ErrInputNotApplied, wantCode: ErrorBackendFailure},
		} {
			t.Run(tc.name, func(t *testing.T) {
				policyInput := moveRelativePolicy()
				policyInput.AllowUnscopedFocus = true
				policy, err := preparePolicy(policyInput)
				if err != nil {
					t.Fatal(err)
				}
				driver := &fakeDriver{
					callError: func(call driverCall) error {
						if call.operation == OperationMoveRelative {
							return tc.err
						}
						return nil
					},
				}
				session, err := newSession(policy, driver, swayWaylandCapabilities())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = session.Close() })

				result, err := session.Execute(t.Context(), ActionRequest{
					Operation:    OperationMoveRelative,
					Confirmed:    true,
					MoveRelative: &MoveRelativeAction{DX: 10, DY: 5},
				})
				var actionErr *ActionError
				if !errors.As(err, &actionErr) || actionErr.Code != tc.wantCode || result.Status != ActionFailed {
					t.Fatalf("driver error result = %+v, %v; want failed/%s", result, err, tc.wantCode)
				}
			})
		}
	})

	t.Run("emulated-absolute mouse backends (macOS/Windows) report unsupported even with allow_unscoped_focus", func(t *testing.T) {
		for _, tc := range []struct {
			goos    string
			backend string
		}{
			{goos: "darwin", backend: "coregraphics"},
			{goos: "windows", backend: "win32"},
		} {
			t.Run(tc.goos, func(t *testing.T) {
				caps := availableCapabilities()
				caps.Runtime.GOOS = tc.goos
				caps.Mouse.Backend = tc.backend

				policyInput := moveRelativePolicy()
				policyInput.AllowUnscopedFocus = true
				policy, err := preparePolicy(policyInput)
				if err != nil {
					t.Fatal(err)
				}
				session, err := newSession(policy, &fakeDriver{}, caps)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = session.Close() })

				capEntry, ok := session.capability(OperationMoveRelative)
				if !ok || capEntry.Available || capEntry.UnavailableCode != ErrorUnsupported {
					t.Fatalf("%s move-relative capability = %+v, want unavailable/unsupported", tc.goos, capEntry)
				}
				_, err = session.Execute(t.Context(), ActionRequest{
					Operation:    OperationMoveRelative,
					Confirmed:    true,
					MoveRelative: &MoveRelativeAction{DX: 5, DY: 5},
				})
				var actionErr *ActionError
				if !errors.As(err, &actionErr) || actionErr.Code != ErrorUnsupported {
					t.Fatalf("%s move-relative execute error = %v, want unsupported", tc.goos, err)
				}
			})
		}
	})

	t.Run("unrelated numeric process window does not hide move-relative discovery on Sway", func(t *testing.T) {
		policy, err := preparePolicy(extendedActionPolicy(OperationActivate))
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, &fakeDriver{}, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		capEntry, ok := session.capability(OperationMoveRelative)
		if !ok || !capEntry.Available || capEntry.PolicyAllowed ||
			!slices.Equal(capEntry.FocusScopeModes, []FocusScopeMode{FocusScopeAppID}) {
			t.Fatalf("move-relative capability with unrelated activate window = %+v", capEntry)
		}
	})
}

func TestMoveRelativeCooperativeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var seen int
	driver := &fakeDriver{
		activeAppID: "blender",
		callHook: func(call driverCall) {
			if call.operation == OperationMoveRelative {
				seen++
				if seen == 2 {
					cancel()
				}
			}
		},
	}
	policy, err := preparePolicy(moveRelativePolicy(WindowTarget{AppID: "blender"}))
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	result, err := session.Execute(ctx, ActionRequest{
		Operation: OperationMoveRelative,
		Confirmed: true,
		MoveRelative: &MoveRelativeAction{
			DX: 100, DY: 0, Steps: 10, DurationMillis: 200,
		},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorCanceled || result.Status != ActionUnverified {
		t.Fatalf("mid-motion cancel = %+v, %v; want unverified/canceled", result, err)
	}
	if got := len(moveRelativeCalls(driver)); got != 2 {
		t.Fatalf("dispatched steps before cancel = %d, want 2", got)
	}
}
