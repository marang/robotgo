package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

type fakeVisualWaitSession struct {
	fakeSession
	waitChangeResult agent.WaitVisualResult
	waitChangeErr    error
	waitStableResult agent.WaitVisualResult
	waitStableErr    error
	lastWaitChange   agent.WaitChangeRequest
	lastWaitStable   agent.WaitStableRequest
}

func (f *fakeVisualWaitSession) FindColor(_ context.Context, _ agent.FindColorRequest) (agent.FindColorResult, error) {
	return agent.FindColorResult{}, nil
}

func (f *fakeVisualWaitSession) WaitColor(_ context.Context, _ agent.WaitColorRequest) (agent.WaitColorResult, error) {
	return agent.WaitColorResult{}, nil
}

func (f *fakeVisualWaitSession) ReleaseObservation(_ string) error { return nil }

func (f *fakeVisualWaitSession) WaitChange(_ context.Context, req agent.WaitChangeRequest) (agent.WaitVisualResult, error) {
	f.lastWaitChange = req
	return f.waitChangeResult, f.waitChangeErr
}

func (f *fakeVisualWaitSession) WaitStable(_ context.Context, req agent.WaitStableRequest) (agent.WaitVisualResult, error) {
	f.lastWaitStable = req
	return f.waitStableResult, f.waitStableErr
}

func TestWaitChangeAndWaitStableMCPTools(t *testing.T) {
	session := &fakeVisualWaitSession{
		waitChangeResult: agent.WaitVisualResult{
			SchemaVersion:  agent.ConditionSchemaVersion,
			ConditionID:    "condition-1",
			Operation:      agent.OperationWaitChange,
			Status:         agent.ConditionMatched,
			Matched:        true,
			Attempts:       1,
			Diff:           0.42,
			ObservationID:  "observation-10",
			UsedDamageRing: true,
		},
		waitStableResult: agent.WaitVisualResult{
			SchemaVersion:  agent.ConditionSchemaVersion,
			ConditionID:    "condition-2",
			Operation:      agent.OperationWaitStable,
			Status:         agent.ConditionMatched,
			Matched:        true,
			Attempts:       2,
			Diff:           0.002,
			ObservationID:  "observation-11",
			UsedDamageRing: true,
		},
	}

	server, err := New(session)
	if err != nil {
		t.Fatal(err)
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()
	defer func() {
		cancel()
		if err := <-serverErr; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("server.Run: %v", err)
		}
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientSession.Close() }()

	tools, err := clientSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	foundChange, foundStable := false, false
	for _, tool := range tools.Tools {
		if tool.Name == ToolWaitChange {
			foundChange = true
		}
		if tool.Name == ToolWaitStable {
			foundStable = true
		}
	}
	if !foundChange || !foundStable {
		t.Fatalf("expected %s and %s in tools, got change=%v stable=%v", ToolWaitChange, ToolWaitStable, foundChange, foundStable)
	}

	changeRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolWaitChange,
		Arguments: map[string]any{
			"region":     map[string]any{"x": 0, "y": 0, "width": 50, "height": 50, "display_id": 0},
			"min_diff":   0.05,
			"timeout_ms": 500,
		},
	})
	if err != nil || changeRes.IsError {
		t.Fatalf("robotgo_wait_change failed: %+v, %v", changeRes, err)
	}
	var changeOut WaitVisualOutput
	raw, _ := json.Marshal(changeRes.StructuredContent)
	if err := json.Unmarshal(raw, &changeOut); err != nil {
		t.Fatalf("unmarshal changeOut: %v", err)
	}
	if changeOut.Result == nil || !changeOut.Result.Matched || changeOut.Result.ObservationID != "observation-10" {
		t.Fatalf("unexpected changeOut: %+v", changeOut)
	}
	if session.lastWaitChange.MinDiff != 0.05 || session.lastWaitChange.TimeoutMillis != 500 {
		t.Fatalf("forwarded request mismatch: %+v", session.lastWaitChange)
	}

	stableRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: ToolWaitStable,
		Arguments: map[string]any{
			"region":      map[string]any{"x": 0, "y": 0, "width": 50, "height": 50, "display_id": 0},
			"stable_ms":   120,
			"noise_floor": 0.01,
			"timeout_ms":  500,
		},
	})
	if err != nil || stableRes.IsError {
		t.Fatalf("robotgo_wait_stable failed: %+v, %v", stableRes, err)
	}
	var stableOut WaitVisualOutput
	raw, _ = json.Marshal(stableRes.StructuredContent)
	if err := json.Unmarshal(raw, &stableOut); err != nil {
		t.Fatalf("unmarshal stableOut: %v", err)
	}
	if stableOut.Result == nil || !stableOut.Result.Matched || stableOut.Result.ObservationID != "observation-11" {
		t.Fatalf("unexpected stableOut: %+v", stableOut)
	}
	if session.lastWaitStable.StableMillis != 120 || session.lastWaitStable.NoiseFloor != 0.01 {
		t.Fatalf("forwarded stable request mismatch: %+v", session.lastWaitStable)
	}
}
