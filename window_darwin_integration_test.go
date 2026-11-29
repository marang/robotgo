//go:build darwin && darwinintegration

package robotgo

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go.izoone.com/robotgo/internal/accessibility"
)

const darwinWindowFixtureTitle = "RobotGo AX Window Fixture"

type darwinWindowFixtureState struct {
	Active    bool `json:"active"`
	Visible   bool `json:"visible"`
	Minimized bool `json:"minimized"`
	Closed    bool `json:"closed"`
	KeyDown   bool `json:"keyDown"`
	KeyUp     bool `json:"keyUp"`
}

type darwinWindowFixture struct {
	cmd    *exec.Cmd
	input  io.Writer
	output *bufio.Scanner
	waited bool
}

func TestDarwinWindowRuntime(t *testing.T) {
	if os.Getenv("ROBOTGO_REQUIRE_DARWIN_WINDOW_INTEGRATION") != "1" {
		t.Skip("requires an isolated macOS GUI runner with Accessibility granted")
	}
	binary := os.Getenv("ROBOTGO_DARWIN_WINDOW_FIXTURE")
	peerBinary := os.Getenv("ROBOTGO_DARWIN_FOCUS_FIXTURE")
	if !filepath.IsAbs(binary) || !filepath.IsAbs(peerBinary) {
		t.Fatal("run the owned AppKit fixture through scripts/run-macos-window-evidence.sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	if capability := accessibility.Probe(ctx); !capability.Available {
		t.Fatalf("Accessibility preflight failed: %s", capability.Reason)
	}

	t.Run("owned-window-lifecycle", func(t *testing.T) {
		fixture := activateDarwinWindowFixture(t, ctx, binary, peerBinary)
		pid := fixture.cmd.Process.Pid
		if err := MinWindowE(pid, true); err != nil {
			t.Fatalf("minimize owned fixture: %v", err)
		}
		fixture.waitForState(t, "minimization", func(state darwinWindowFixtureState) bool {
			return state.Minimized && !state.Closed
		})

		if err := MinWindowE(pid, false); err != nil {
			t.Fatalf("restore owned fixture: %v", err)
		}
		fixture.waitForState(t, "restoration", func(state darwinWindowFixtureState) bool {
			return state.Visible && !state.Minimized && !state.Closed
		})

		if err := CloseWindowE(pid); err != nil {
			t.Fatalf("close owned fixture: %v", err)
		}
		fixture.waitForState(t, "graceful close", func(state darwinWindowFixtureState) bool {
			return state.Closed && !state.Visible
		})
		t.Log("verified Accessibility inspection, activation, minimize/restore, and graceful close")
	})

	t.Run("owned-input", func(t *testing.T) {
		fixture := activateDarwinWindowFixture(t, ctx, binary, peerBinary, "--pointer-target")
		pid := fixture.cmd.Process.Pid
		bounds := inspectDarwinFixtureWindow(t, ctx, pid)
		exerciseDarwinFixtureInput(t, fixture, pid, bounds)
		t.Log("verified owned pointer motion and PID-targeted key delivery")
	})

	t.Run("cancellation-reaps-fixture", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		t.Cleanup(cancel)
		fixture := startDarwinWindowFixture(t, ctx, binary)
		if !fixture.state(t).Visible {
			t.Fatal("fixture did not open a window before cancellation")
		}
		cancel()
		if err := fixture.wait(); !errors.Is(err, context.Canceled) || !fixture.cmd.ProcessState.Success() {
			t.Fatalf("cancellation did not gracefully reap the owned fixture: %v", err)
		}
	})
}

func activateDarwinWindowFixture(t *testing.T, ctx context.Context, binary, peerBinary string, args ...string) *darwinWindowFixture {
	t.Helper()
	fixture := startDarwinWindowFixture(t, ctx, binary, args...)
	pid := fixture.cmd.Process.Pid
	fixture.state(t) // Wait for the AppKit event loop before asking Accessibility.
	inspectDarwinFixtureWindow(t, ctx, pid)
	if fixture.state(t).Active {
		// AppKit can activate a newly launched fixture by itself. Use a second
		// owned process for the focus handoff so ActivePid must change the state.
		peer := startDarwinWindowFixture(t, ctx, peerBinary)
		if !peer.state(t).Active {
			response := fixture.control(t, fmt.Sprintf("yield %d\n", peer.cmd.Process.Pid))
			if response != "yielded" && response != "inactive" {
				t.Fatalf("unexpected response from the target fixture during focus handoff: %q", response)
			}
			if peer.control(t, "activate\n") != "requested" {
				t.Fatal("peer fixture did not request activation")
			}
		}
		peer.waitForState(t, "peer activation", func(state darwinWindowFixtureState) bool { return state.Active })
		if peer.control(t, fmt.Sprintf("yield %d\n", pid)) != "yielded" {
			t.Fatal("active peer fixture did not yield to the test target")
		}
		t.Log("established inactive target with an owned AppKit peer")
	}
	fixture.waitForState(t, "an inactive visible window before activation", func(state darwinWindowFixtureState) bool {
		return !state.Active && state.Visible && !state.Minimized && !state.Closed
	})
	if err := ActivePid(pid); err != nil {
		t.Fatalf("activate owned fixture: %v", err)
	}
	fixture.waitForState(t, "activation", func(state darwinWindowFixtureState) bool {
		return state.Active && state.Visible && !state.Closed
	})
	return fixture
}

func inspectDarwinFixtureWindow(t *testing.T, ctx context.Context, pid int) accessibility.Bounds {
	t.Helper()
	snapshot, err := accessibility.Inspect(ctx, accessibility.Target{
		ProcessID: pid, ExpectedTitle: darwinWindowFixtureTitle,
	}, accessibility.Limits{
		MaxElements: 8, MaxDepth: 1, MaxStringBytes: 128,
		MaxReferenceBytes: 512, MaxTotalReferenceBytes: 4096,
		AllowedRoles: map[string]bool{"window": true}, ReadName: true, ReadBounds: true,
	})
	defer func() {
		for i := range snapshot.Nodes {
			clear(snapshot.Nodes[i].Reference)
		}
		clear(snapshot.Nodes)
	}()
	if err != nil {
		t.Fatalf("inspect exactly the owned fixture window: %v", err)
	}
	if snapshot.Backend != accessibility.BackendMacOSAccessibility || len(snapshot.Nodes) == 0 ||
		snapshot.Nodes[0].Role != "window" || snapshot.Nodes[0].Name != darwinWindowFixtureTitle {
		t.Fatal("Accessibility inspection did not return the synthetic window")
	}
	bounds := snapshot.Nodes[0].Bounds
	if bounds == nil || bounds.Width <= 0 || bounds.Height <= 0 {
		t.Fatal("Accessibility inspection did not return valid synthetic window bounds")
	}
	return *bounds
}

func exerciseDarwinFixtureInput(t *testing.T, fixture *darwinWindowFixture, pid int, bounds accessibility.Bounds) {
	t.Helper()
	originalX, originalY, err := LocationE()
	if err != nil {
		t.Fatalf("read initial pointer position: %v", err)
	}
	targetX, targetY := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
	if targetX == originalX && targetY == originalY {
		targetX++
	}
	fixture.checkPointerPoint(t, targetX, targetY)
	defer func() {
		if err := MoveE(originalX, originalY); err != nil {
			t.Errorf("restore pointer: %v", err)
			return
		}
		if !waitForDarwinPointerPosition(originalX, originalY) {
			t.Error("pointer did not return to its initial position")
		}
	}()
	if err := MoveE(targetX, targetY); err != nil {
		t.Fatalf("move pointer within the owned window: %v", err)
	}
	if !waitForDarwinPointerPosition(targetX, targetY) {
		t.Fatal("pointer did not reach the requested point in the owned window")
	}
	fixture.checkPointerPoint(t, targetX, targetY)

	const key = F12
	if err := KeyDown(key, pid); err != nil {
		t.Fatalf("post key down to the owned fixture PID: %v", err)
	}
	held := true
	defer func() {
		if held {
			if err := KeyUp(key, pid); err != nil {
				t.Errorf("release fixture key after failure: %v", err)
			}
		}
	}()
	fixture.waitForState(t, "targeted key down", func(state darwinWindowFixtureState) bool {
		return state.KeyDown && !state.KeyUp
	})
	if err := KeyUp(key, pid); err != nil {
		t.Fatalf("post key up to the owned fixture PID: %v", err)
	}
	held = false
	fixture.waitForState(t, "targeted key up", func(state darwinWindowFixtureState) bool {
		return state.KeyDown && state.KeyUp
	})
}

func waitForDarwinPointerPosition(x, y int) bool {
	deadline := time.Now().Add(2 * time.Second)
	for {
		actualX, actualY, err := LocationE()
		if err == nil && actualX == x && actualY == y {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func startDarwinWindowFixture(t *testing.T, ctx context.Context, binary string, args ...string) *darwinWindowFixture {
	t.Helper()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	closeInput := sync.OnceValue(input.Close)
	cmd.Cancel = closeInput
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = closeInput()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = closeInput()
		_ = output.Close()
		t.Fatalf("start owned AppKit fixture: %v", err)
	}
	fixture := &darwinWindowFixture{cmd: cmd, input: input, output: bufio.NewScanner(output)}
	t.Cleanup(func() {
		_ = closeInput()
		if !fixture.waited {
			if err := fixture.wait(); err != nil {
				t.Errorf("reap owned AppKit fixture: %v", err)
			}
		}
	})
	return fixture
}

func (fixture *darwinWindowFixture) wait() error {
	fixture.waited = true
	return fixture.cmd.Wait()
}

func (fixture *darwinWindowFixture) control(t *testing.T, command string) string {
	t.Helper()
	if _, err := io.WriteString(fixture.input, command); err != nil {
		t.Fatalf("send focus command to owned fixture: %v", err)
	}
	if !fixture.output.Scan() {
		t.Fatal("owned fixture did not respond to focus command")
	}
	return fixture.output.Text()
}

func (fixture *darwinWindowFixture) state(t *testing.T) darwinWindowFixtureState {
	t.Helper()
	if _, err := io.WriteString(fixture.input, "state\n"); err != nil {
		t.Fatalf("request owned fixture state: %v", err)
	}
	var state darwinWindowFixtureState
	if !fixture.output.Scan() || json.Unmarshal(fixture.output.Bytes(), &state) != nil {
		t.Fatal("owned fixture did not return a valid state")
	}
	return state
}

func (fixture *darwinWindowFixture) checkPointerPoint(t *testing.T, x, y int) {
	t.Helper()
	if _, err := fmt.Fprintf(fixture.input, "point %d %d\n", x, y); err != nil {
		t.Fatalf("request verification of the owned pointer point: %v", err)
	}
	if !fixture.output.Scan() {
		t.Fatal("the owned fixture did not verify the pointer target")
	}
	switch result := fixture.output.Text(); result {
	case "owned":
	case "inactive", "missing", "outside", "invalid-bounds", "occluded":
		t.Fatalf("the owned window cannot safely receive the pointer: %s", result)
	default:
		t.Fatal("the owned fixture did not return a valid visibility result")
	}
}

func (fixture *darwinWindowFixture) waitForState(t *testing.T, operation string, matches func(darwinWindowFixtureState) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := fixture.state(t)
		if matches(state) {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("fixture did not observe %s, last state %+v", operation, state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
