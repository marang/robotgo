package agent

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"slices"
	"testing"
	"time"
)

func holdLeasePolicy(windows ...WindowTarget) Policy {
	policy := extendedActionPolicy(
		OperationHoldAcquire,
		OperationHoldRelease,
		OperationMove,
		OperationMoveRelative,
		OperationView,
	)
	policy.AllowedWindows = windows
	policy.AllowUnscopedFocus = false
	policy.AllowedDisplayIDs = []int{0}
	policy.AllowedMouseButtons = []MouseButton{MouseButtonLeft, MouseButtonMiddle, MouseButtonRight}
	policy.AllowedModifiers = []KeyModifier{KeyModifierShift, KeyModifierControl, KeyModifierAlt, KeyModifierMeta}
	policy.AllowedKeys = []string{"space", "c"}
	policy.MaxActions = 30
	policy.MaxHoldMillis = 15_000
	policy.MaxConcurrentHolds = 3
	policy.MaxRelativeDistance = 1000
	policy.MaxRelativeSteps = 60
	policy.MaxRelativeDurationMillis = 2_000
	policy.AllowFullDisplayView = true
	policy.MaxViewSourcePixels = 100 * 100
	policy.MaxViewEncodedBytes = 1 << 20
	policy.MaxViewWidth = 100
	policy.MaxViewHeight = 100
	policy.MaxViews = 10
	policy.MaxConcurrentViews = 1
	policy.MaxObservations = 10
	policy.MinViewIntervalMillis = 1
	policy.ViewTimeoutMillis = 2_000
	policy.MinActionIntervalMillis = 1
	policy.SessionTimeoutMillis = 30_000
	return policy
}

func solidTestImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 12, G: 34, B: 56, A: 255})
		}
	}
	return img
}

func intPtr(v int) *int { return &v }

func inputToggleCalls(driver *fakeDriver) []driverCall {
	driver.mu.Lock()
	defer driver.mu.Unlock()
	var out []driverCall
	for _, call := range driver.calls {
		if call.operation == OperationDrag ||
			(call.operation == OperationKeyChord && call.text == "") ||
			call.operation == OperationMove ||
			call.operation == OperationMoveRelative {
			out = append(out, call)
		}
	}
	return out
}

func TestHoldLeasePolicyValidationAndHardCaps(t *testing.T) {
	t.Run("accepts valid hold policy from JSON", func(t *testing.T) {
		raw := `{
			"allowed_operations": ["hold.acquire", "hold.release"],
			"allowed_mouse_buttons": ["left", "center", "right"],
			"allowed_modifiers": ["shift"],
			"allowed_keys": ["space"],
			"allowed_windows": [{"kind": "app", "app_id": "blender"}],
			"max_actions": 20,
			"max_hold_ms": 15000,
			"max_concurrent_holds": 3,
			"min_action_interval_ms": 1,
			"session_timeout_ms": 30000
		}`
		var policy Policy
		if err := json.Unmarshal([]byte(raw), &policy); err != nil {
			t.Fatalf("unmarshal policy: %v", err)
		}
		if err := ValidatePolicy(policy); err != nil {
			t.Fatalf("ValidatePolicy: %v", err)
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
			name:   "zero max_hold_ms",
			mutate: func(p *Policy) { p.MaxHoldMillis = 0 },
		},
		{
			name:   "negative max_hold_ms",
			mutate: func(p *Policy) { p.MaxHoldMillis = -1 },
		},
		{
			name:   "max_hold_ms exceeds 60s hard cap",
			mutate: func(p *Policy) { p.MaxHoldMillis = maxAgentHoldMillis + 1 },
		},
		{
			name:   "zero max_concurrent_holds",
			mutate: func(p *Policy) { p.MaxConcurrentHolds = 0 },
		},
		{
			name:   "max_concurrent_holds exceeds hard cap",
			mutate: func(p *Policy) { p.MaxConcurrentHolds = maxAgentConcurrentHolds + 1 },
		},
		{
			name: "no allowed mouse buttons, modifiers, or keys",
			mutate: func(p *Policy) {
				p.AllowedMouseButtons = nil
				p.AllowedModifiers = nil
				p.AllowedKeys = nil
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			policy := holdLeasePolicy(WindowTarget{AppID: "blender"})
			policy.AllowedOperations = []Operation{OperationHoldAcquire, OperationHoldRelease}
			tc.mutate(&policy)
			if err := ValidatePolicy(policy); err == nil {
				t.Fatalf("ValidatePolicy unexpectedly accepted %s", tc.name)
			}
		})
	}
}

func TestHoldAcquireFollowUpActionsAndExplicitRelease(t *testing.T) {
	driver := &fakeDriver{
		activeAppID:   "blender",
		activeTitle:   "Scene.blend - Blender",
		captureImages: []image.Image{solidTestImage(100, 100), solidTestImage(100, 100)},
	}
	policy, err := preparePolicy(holdLeasePolicy(WindowTarget{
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
	now := time.Unix(1000, 0)
	session.now = func() time.Time { return now }

	// 1. Acquire mouse-button hold with atomic starting coordinate.
	acqMouse, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetMouseButton,
			Button:         MouseButtonMiddle,
			DurationMillis: 5_000,
			StartX:         intPtr(25),
			StartY:         intPtr(30),
			DisplayID:      intPtr(0),
			TargetAppID:    "blender",
		},
	})
	if err != nil || acqMouse.Status != ActionSucceeded || acqMouse.Hold == nil || !validHoldID(acqMouse.Hold.HoldID) {
		t.Fatalf("mouse hold acquire = %+v, %v", acqMouse, err)
	}
	mouseHoldID := acqMouse.Hold.HoldID

	// 2. Acquire concurrent modifier hold (shift).
	now = now.Add(50 * time.Millisecond)
	acqMod, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetModifier,
			Modifier:       KeyModifierShift,
			DurationMillis: 5_000,
		},
	})
	if err != nil || acqMod.Status != ActionSucceeded || acqMod.Hold == nil {
		t.Fatalf("modifier hold acquire = %+v, %v", acqMod, err)
	}
	modHoldID := acqMod.Hold.HoldID

	// 3. Acquire concurrent allow-listed key hold (space).
	now = now.Add(50 * time.Millisecond)
	acqKey, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetKey,
			Key:            "space",
			DurationMillis: 5_000,
		},
	})
	if err != nil || acqKey.Status != ActionSucceeded || acqKey.Hold == nil {
		t.Fatalf("key hold acquire = %+v, %v", acqKey, err)
	}
	keyHoldID := acqKey.Hold.HoldID

	// 4. Exceeding max_concurrent_holds (3) fails closed.
	now = now.Add(50 * time.Millisecond)
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetMouseButton,
			Button:         MouseButtonRight,
			DurationMillis: 1_000,
		},
	})
	var actionErr *ActionError
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
		t.Fatalf("exceeding max_concurrent_holds error = %v, want policy-denied", err)
	}

	// 5. Follow-up pointer.move with active require_hold_id succeeds.
	now = now.Add(50 * time.Millisecond)
	moveRes, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move: &MoveAction{
			X: 40, Y: 50, DisplayID: 0, RequireHoldID: mouseHoldID,
		},
	})
	if err != nil || moveRes.Status != ActionSucceeded {
		t.Fatalf("pointer.move with require_hold_id = %+v, %v", moveRes, err)
	}

	// 6. Follow-up pointer.move-relative with active require_hold_id succeeds.
	now = now.Add(50 * time.Millisecond)
	relRes, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationMoveRelative,
		Confirmed: true,
		MoveRelative: &MoveRelativeAction{
			DX: 30, DY: -12, Steps: 3, RequireHoldID: modHoldID,
		},
	})
	if err != nil || relRes.Status != ActionSucceeded {
		t.Fatalf("pointer.move-relative with require_hold_id = %+v, %v", relRes, err)
	}

	// 7. Follow-up desktop.view with active require_hold_id succeeds.
	now = now.Add(50 * time.Millisecond)
	view, err := session.View(t.Context(), ViewRequest{
		FullDisplayID: intPtr(0),
		RequireHoldID: keyHoldID,
	})
	if err != nil || view == nil {
		t.Fatalf("desktop.view with require_hold_id = %v, %v", view, err)
	}
	_ = view.Close()

	// 8. Explicit release succeeds without confirmation, and subsequent calls fail closed with ErrorHoldReleased.
	now = now.Add(50 * time.Millisecond)
	relHold, err := session.Execute(t.Context(), ActionRequest{
		Operation:   OperationHoldRelease,
		HoldRelease: &HoldReleaseAction{HoldID: mouseHoldID},
	})
	if err != nil || relHold.Status != ActionSucceeded {
		t.Fatalf("hold.release = %+v, %v", relHold, err)
	}

	// Second release fails with ErrorHoldReleased.
	now = now.Add(50 * time.Millisecond)
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation:   OperationHoldRelease,
		HoldRelease: &HoldReleaseAction{HoldID: mouseHoldID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldReleased {
		t.Fatalf("duplicate hold.release error = %v, want hold-lease-released", err)
	}

	// Follow-up move/move-relative/view referencing released hold fails closed.
	now = now.Add(50 * time.Millisecond)
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0, RequireHoldID: mouseHoldID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldReleased {
		t.Fatalf("move with released hold error = %v, want hold-lease-released", err)
	}
	now = now.Add(50 * time.Millisecond)
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation:    OperationMoveRelative,
		Confirmed:    true,
		MoveRelative: &MoveRelativeAction{DX: 5, DY: 0, RequireHoldID: mouseHoldID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldReleased {
		t.Fatalf("move-relative with released hold error = %v, want hold-lease-released", err)
	}
	now = now.Add(50 * time.Millisecond)
	_, err = session.View(t.Context(), ViewRequest{
		FullDisplayID: intPtr(0),
		RequireHoldID: mouseHoldID,
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldReleased {
		t.Fatalf("view with released hold error = %v, want hold-lease-released", err)
	}

	// Unknown well-formed hold ID fails closed with ErrorHoldInvalid.
	unknownID := "hold-0123456789abcdef0123456789abcdef"
	now = now.Add(50 * time.Millisecond)
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0, RequireHoldID: unknownID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldInvalid {
		t.Fatalf("move with unknown hold error = %v, want hold-lease-invalid", err)
	}

	// Verify atomic start move occurred immediately before middle-button down.
	calls := inputToggleCalls(driver)
	if len(calls) < 2 || calls[0].operation != OperationMove || calls[0].x != 25 || calls[0].y != 30 ||
		calls[1].operation != OperationDrag || calls[1].button != MouseButtonMiddle || !calls[1].down {
		t.Fatalf("unexpected initial atomic hold sequence: %+v", calls[:min(4, len(calls))])
	}
}

func TestHoldLeaseAutoExpiresAndFailsStaleFollowUps(t *testing.T) {
	released := make(chan driverCall, 4)
	driver := &fakeDriver{
		activeAppID:   "blender",
		captureImages: []image.Image{solidTestImage(100, 100)},
		callHook: func(call driverCall) {
			if call.operation == OperationDrag && !call.down {
				released <- call
			}
		},
	}
	policyInput := holdLeasePolicy()
	policyInput.AllowUnscopedFocus = true
	policy, err := preparePolicy(policyInput)
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	acq, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetMouseButton,
			Button:         MouseButtonRight,
			DurationMillis: 40,
		},
	})
	if err != nil || acq.Hold == nil {
		t.Fatalf("acquire short hold = %+v, %v", acq, err)
	}
	holdID := acq.Hold.HoldID

	// Wait for server-side TTL timer to auto-release without any client action.
	select {
	case call := <-released:
		if call.button != MouseButtonRight || call.down {
			t.Fatalf("auto-release call = %+v", call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server-side hold auto-release")
	}

	// Every follow-up operation referencing the expired hold fails closed with ErrorHoldExpired.
	var actionErr *ActionError
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 10, Y: 10, DisplayID: 0, RequireHoldID: holdID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired {
		t.Fatalf("move after expiry error = %v, want hold-lease-expired", err)
	}
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation:    OperationMoveRelative,
		Confirmed:    true,
		MoveRelative: &MoveRelativeAction{DX: 5, DY: 0, RequireHoldID: holdID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired {
		t.Fatalf("move-relative after expiry error = %v, want hold-lease-expired", err)
	}
	_, err = session.View(t.Context(), ViewRequest{
		FullDisplayID: intPtr(0),
		RequireHoldID: holdID,
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired {
		t.Fatalf("view after expiry error = %v, want hold-lease-expired", err)
	}
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation:   OperationHoldRelease,
		HoldRelease: &HoldReleaseAction{HoldID: holdID},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired {
		t.Fatalf("hold.release after expiry error = %v, want hold-lease-expired", err)
	}
}

func TestHoldLeaseLIFOCleanupOnCloseAndSessionTimeout(t *testing.T) {
	t.Run("Session.Close releases active holds in reverse acquisition order", func(t *testing.T) {
		var releaseOrder []string
		driver := &fakeDriver{
			callHook: func(call driverCall) {
				if call.operation == OperationDrag && !call.down {
					releaseOrder = append(releaseOrder, "mouse:"+string(call.button))
				}
				if call.operation == OperationKeyChord && call.text == "" && !call.down {
					releaseOrder = append(releaseOrder, "key:"+call.key)
				}
			},
		}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1000, 0)
		session.now = func() time.Time { return now }

		// Acquire in order: mouse:center -> modifier:shift -> key:space.
		for _, req := range []HoldAcquireAction{
			{Kind: HoldTargetMouseButton, Button: MouseButtonMiddle, DurationMillis: 10_000},
			{Kind: HoldTargetModifier, Modifier: KeyModifierShift, DurationMillis: 10_000},
			{Kind: HoldTargetKey, Key: "space", DurationMillis: 10_000},
		} {
			now = now.Add(50 * time.Millisecond)
			if _, err := session.Execute(t.Context(), ActionRequest{
				Operation: OperationHoldAcquire, Confirmed: true, HoldAcquire: &req,
			}); err != nil {
				t.Fatalf("acquire %+v: %v", req, err)
			}
		}

		if err := session.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		want := []string{"key:space", "key:shift", "mouse:center"}
		if !slices.Equal(releaseOrder, want) {
			t.Fatalf("LIFO release order = %v, want %v", releaseOrder, want)
		}
	})

	t.Run("session timeout auto-releases active holds in LIFO order before Close", func(t *testing.T) {
		done := make(chan string, 4)
		driver := &fakeDriver{
			callHook: func(call driverCall) {
				if call.operation == OperationDrag && !call.down {
					done <- "mouse:" + string(call.button)
				}
				if call.operation == OperationKeyChord && call.text == "" && !call.down {
					done <- "key:" + call.key
				}
			},
		}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.SessionTimeoutMillis = 120
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 10_000},
		}); err != nil {
			t.Fatalf("acquire mouse: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetModifier, Modifier: KeyModifierControl, DurationMillis: 10_000},
		}); err != nil {
			t.Fatalf("acquire modifier: %v", err)
		}

		var got []string
		timeout := time.After(2 * time.Second)
		for len(got) < 2 {
			select {
			case ev := <-done:
				got = append(got, ev)
			case <-timeout:
				t.Fatalf("timed out waiting for session-timeout LIFO cleanup; got %v", got)
			}
		}
		want := []string{"key:ctrl", "mouse:left"}
		if !slices.Equal(got, want) {
			t.Fatalf("session timeout LIFO release = %v, want %v", got, want)
		}
	})
}

func TestHoldLeaseFailedAutoReleasePropagatesInputTainted(t *testing.T) {
	failRelease := true
	releaseAttempted := make(chan struct{}, 2)
	driver := &fakeDriver{
		callError: func(call driverCall) error {
			if call.operation == OperationDrag && !call.down {
				select {
				case releaseAttempted <- struct{}{}:
				default:
				}
				if failRelease {
					return errors.New("synthetic release failure")
				}
			}
			return nil
		},
	}
	policyInput := holdLeasePolicy()
	policyInput.AllowUnscopedFocus = true
	policy, err := preparePolicy(policyInput)
	if err != nil {
		t.Fatal(err)
	}
	session, err := newSession(policy, driver, swayWaylandCapabilities())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := session.Execute(t.Context(), ActionRequest{
		Operation: OperationHoldAcquire,
		Confirmed: true,
		HoldAcquire: &HoldAcquireAction{
			Kind:           HoldTargetMouseButton,
			Button:         MouseButtonLeft,
			DurationMillis: 30,
		},
	}); err != nil {
		t.Fatalf("acquire hold: %v", err)
	}

	select {
	case <-releaseAttempted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-release attempt")
	}
	// Give expireHoldLease a moment to finish updating inputTainted under dispatchMu.
	time.Sleep(15 * time.Millisecond)

	// Subsequent action and View must fail closed with ErrorCleanupFailed.
	var actionErr *ActionError
	_, err = session.Execute(t.Context(), ActionRequest{
		Operation: OperationMove,
		Move:      &MoveAction{X: 5, Y: 5, DisplayID: 0},
	})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorCleanupFailed {
		t.Fatalf("move while tainted error = %v, want cleanup-failed", err)
	}
	_, err = session.View(t.Context(), ViewRequest{FullDisplayID: intPtr(0)})
	if !errors.As(err, &actionErr) || actionErr.Code != ErrorCleanupFailed {
		t.Fatalf("view while tainted error = %v, want cleanup-failed", err)
	}

	// First Close retries release and fails while retaining ownership; second Close succeeds once backend recovers.
	if err := session.Close(); !errors.Is(err, ErrInputCleanup) {
		t.Fatalf("first Close error = %v, want ErrInputCleanup", err)
	}
	driver.mu.Lock()
	failRelease = false
	driver.mu.Unlock()
	if err := session.Close(); err != nil {
		t.Fatalf("retry Close after recovery = %v", err)
	}
}

func TestHoldLeaseRegressionEdgeCases(t *testing.T) {
	t.Run("Close still releases earlier holds when newest hold fails to release", func(t *testing.T) {
		var released []string
		failSpace := true
		driver := &fakeDriver{
			callError: func(call driverCall) error {
				if call.operation == OperationKeyChord && call.text == "" && !call.down && call.key == "space" && failSpace {
					return errors.New("stuck space release")
				}
				return nil
			},
			callHook: func(call driverCall) {
				if call.operation == OperationDrag && !call.down {
					released = append(released, "mouse:"+string(call.button))
				}
				if call.operation == OperationKeyChord && call.text == "" && !call.down {
					released = append(released, "key:"+call.key)
				}
			},
		}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1000, 0)
		session.now = func() time.Time { return now }

		for _, req := range []HoldAcquireAction{
			{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 10_000},
			{Kind: HoldTargetModifier, Modifier: KeyModifierShift, DurationMillis: 10_000},
			{Kind: HoldTargetKey, Key: "space", DurationMillis: 10_000},
		} {
			now = now.Add(50 * time.Millisecond)
			if _, err := session.Execute(t.Context(), ActionRequest{
				Operation: OperationHoldAcquire, Confirmed: true, HoldAcquire: &req,
			}); err != nil {
				t.Fatalf("acquire %+v: %v", req, err)
			}
		}

		if err := session.Close(); !errors.Is(err, ErrInputCleanup) {
			t.Fatalf("first Close error = %v, want ErrInputCleanup", err)
		}
		// Earlier holds (shift and mouse:left) must still have been released in LIFO order.
		want := []string{"key:space", "key:shift", "mouse:left"}
		if !slices.Equal(released, want) {
			t.Fatalf("Close release attempts = %v, want %v", released, want)
		}

		// Retry Close releases only the remaining stuck space key.
		driver.mu.Lock()
		failSpace = false
		driver.mu.Unlock()
		if err := session.Close(); err != nil {
			t.Fatalf("second Close after recovery = %v", err)
		}
	})

	t.Run("click, drag, and keyboard.chord fail closed before I/O when conflicting with active hold", func(t *testing.T) {
		driver := &fakeDriver{activeAppID: "blender"}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.AllowedOperations = append(policyInput.AllowedOperations, OperationClick, OperationDrag, OperationKeyChord)
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		now := time.Unix(1000, 0)
		session.now = func() time.Time { return now }

		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 10_000},
		}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(50 * time.Millisecond)
		if _, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetModifier, Modifier: KeyModifierShift, DurationMillis: 10_000},
		}); err != nil {
			t.Fatal(err)
		}

		beforeCalls := len(inputToggleCalls(driver))
		var actionErr *ActionError
		now = now.Add(50 * time.Millisecond)
		_, err = session.Execute(t.Context(), ActionRequest{
			Operation: OperationClick,
			Click:     &ClickAction{Button: MouseButtonLeft},
		})
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
			t.Fatalf("conflicting click error = %v, want policy-denied", err)
		}

		now = now.Add(50 * time.Millisecond)
		_, err = session.Execute(t.Context(), ActionRequest{
			Operation: OperationDrag,
			Confirmed: true,
			Drag:      &DragAction{StartX: 5, StartY: 5, EndX: 20, EndY: 20, DisplayID: 0, Button: MouseButtonLeft, DurationMillis: 50},
		})
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
			t.Fatalf("conflicting drag error = %v, want policy-denied", err)
		}

		now = now.Add(50 * time.Millisecond)
		_, err = session.Execute(t.Context(), ActionRequest{
			Operation: OperationKeyChord,
			Confirmed: true,
			KeyChord:  &KeyChordAction{Key: "c", Modifiers: []KeyModifier{KeyModifierShift}},
		})
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorPolicyDenied {
			t.Fatalf("conflicting chord error = %v, want policy-denied", err)
		}
		if got := len(inputToggleCalls(driver)); got != beforeCalls {
			t.Fatalf("conflicting actions dispatched I/O: before=%d after=%d", beforeCalls, got)
		}
	})

	t.Run("hold.release succeeds even when MaxActions is exhausted and within MinActionIntervalMillis", func(t *testing.T) {
		driver := &fakeDriver{}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.MaxActions = 1
		policyInput.MinActionIntervalMillis = 5_000
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		now := time.Unix(1000, 0)
		session.now = func() time.Time { return now }

		acq, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 10_000},
		})
		if err != nil || acq.Hold == nil {
			t.Fatalf("acquire hold = %+v, %v", acq, err)
		}
		// Immediately release without advancing clock or having remaining MaxActions.
		rel, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldRelease,
			HoldRelease: &HoldReleaseAction{HoldID: acq.Hold.HoldID},
		})
		if err != nil || rel.Status != ActionSucceeded {
			t.Fatalf("hold.release under exhausted MaxActions/rate limit = %+v, %v", rel, err)
		}
	})

	t.Run("interpolated move-relative stops and fails closed when require_hold_id expires mid-motion", func(t *testing.T) {
		driver := &fakeDriver{}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		acq, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonMiddle, DurationMillis: 40},
		})
		if err != nil || acq.Hold == nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)

		res, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationMoveRelative,
			Confirmed: true,
			MoveRelative: &MoveRelativeAction{
				DX: 100, DY: 0, Steps: 10, DurationMillis: 300, RequireHoldID: acq.Hold.HoldID,
			},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired || res.Status != ActionUnverified {
			t.Fatalf("mid-motion hold expiry = %+v, %v; want unverified/hold-lease-expired", res, err)
		}
		if got := len(moveRelativeCalls(driver)); got == 0 || got >= 10 {
			t.Fatalf("expected partial steps before expiry, got %d", got)
		}
	})

	t.Run("canceled caller context during hold.acquire press immediately releases input", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		driver := &fakeDriver{
			callHook: func(call driverCall) {
				if call.operation == OperationDrag && call.down {
					cancel()
				}
			},
		}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		res, err := session.Execute(ctx, ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 10_000},
		})
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorCanceled || res.Hold != nil {
			t.Fatalf("canceled hold.acquire = %+v, %v", res, err)
		}
		calls := inputToggleCalls(driver)
		if len(calls) != 2 || !calls[0].down || calls[1].down {
			t.Fatalf("expected press + immediate cleanup release, got %+v", calls)
		}
	})

	t.Run("asymmetric mouse/keyboard availability reports hold capabilities accurately", func(t *testing.T) {
		caps := swayWaylandCapabilities()
		caps.Mouse.Available = true
		caps.Keyboard.Available = false

		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.AllowedOperations = []Operation{OperationHoldAcquire, OperationHoldRelease}
		policyInput.AllowedMouseButtons = nil
		policyInput.AllowedKeys = []string{"space"}
		policyInput.AllowedModifiers = nil
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, &fakeDriver{}, caps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		acqCap, _ := session.capability(OperationHoldAcquire)
		relCap, _ := session.capability(OperationHoldRelease)
		if acqCap.Available || relCap.Available {
			t.Fatalf("keyboard-only hold policy with Keyboard.Available=false reported available: acq=%+v rel=%+v", acqCap, relCap)
		}
	})

	t.Run("executeAuthorized flushes overdue hold before next action conflict check", func(t *testing.T) {
		driver := &fakeDriver{}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.AllowedOperations = append(policyInput.AllowedOperations, OperationClick)
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		now := time.Now()
		session.now = func() time.Time { return now }

		acq, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonLeft, DurationMillis: 5_000},
		})
		if err != nil || acq.Hold == nil {
			t.Fatalf("acquire failed: %+v, %v", acq, err)
		}
		// Advance the session clock past TTL before the wall-clock AfterFunc fires.
		now = now.Add(6 * time.Second)

		clickRes, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationClick,
			Click:     &ClickAction{Button: MouseButtonLeft},
		})
		if err != nil || clickRes.Status != ActionSucceeded {
			t.Fatalf("click after overdue hold failed: %+v, %v", clickRes, err)
		}
		calls := inputToggleCalls(driver)
		if len(calls) < 2 || !calls[0].down || calls[1].down {
			t.Fatalf("expected overdue hold to release before click, got toggles %+v", calls)
		}
	})

	t.Run("interpolated move-relative aborts promptly when required hold expires mid-interval", func(t *testing.T) {
		driver := &fakeDriver{}
		policyInput := holdLeasePolicy()
		policyInput.AllowUnscopedFocus = true
		policyInput.MaxRelativeSteps = 4
		policyInput.MaxRelativeDurationMillis = 10_000
		policy, err := preparePolicy(policyInput)
		if err != nil {
			t.Fatal(err)
		}
		session, err := newSession(policy, driver, swayWaylandCapabilities())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })

		acq, err := session.Execute(t.Context(), ActionRequest{
			Operation:   OperationHoldAcquire,
			Confirmed:   true,
			HoldAcquire: &HoldAcquireAction{Kind: HoldTargetMouseButton, Button: MouseButtonMiddle, DurationMillis: 60},
		})
		if err != nil || acq.Hold == nil {
			t.Fatalf("acquire failed: %+v, %v", acq, err)
		}
		time.Sleep(10 * time.Millisecond)

		started := time.Now()
		res, err := session.Execute(t.Context(), ActionRequest{
			Operation: OperationMoveRelative,
			Confirmed: true,
			MoveRelative: &MoveRelativeAction{
				DX:             20,
				DY:             0,
				Steps:          2,
				DurationMillis: 5_000,
				RequireHoldID:  acq.Hold.HoldID,
			},
		})
		elapsed := time.Since(started)
		var actionErr *ActionError
		if !errors.As(err, &actionErr) || actionErr.Code != ErrorHoldExpired || res.Status != ActionUnverified {
			t.Fatalf("mid-interval expiry = %+v, %v; want unverified/hold-lease-expired", res, err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("move-relative waited %v instead of aborting promptly on 50ms hold expiry", elapsed)
		}
	})
}
