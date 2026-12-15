package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

type fakeVisualJudgmentSession struct {
	fakeFrameViewSession
	result agent.VisualJudgmentResult
	err    error
	last   agent.VisualJudgmentRequest
}

func (f *fakeVisualJudgmentSession) JudgeVisual(_ context.Context, req agent.VisualJudgmentRequest) (agent.VisualJudgmentResult, error) {
	f.last = req
	return f.result, f.err
}

func TestJudgeVisualMCPToolGatedByAllowImageContent(t *testing.T) {
	sess := &fakeVisualJudgmentSession{
		result: agent.VisualJudgmentResult{
			SchemaVersion: agent.VisualJudgmentSchemaVersion,
			JudgmentID:    "judgment-1",
			ObservationID: "observation-42",
			Provider:      "typesafe-jev",
			Model:         "jev-1.14.0",
			AllPassed:     true,
			Untrusted:     true,
			Answers: map[string]agent.VisualJudgmentAnswer{
				"ready": {Kind: agent.VisualJudgmentKindNoul, Probability: 0.95, Passed: true},
			},
		},
	}

	// 1. Without AllowImageContent, robotgo_judge_visual must NOT be advertised.
	serverDisabled, err := New(sess)
	if err != nil {
		t.Fatal(err)
	}
	cT1, sT1 := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	done1 := make(chan error, 1)
	go func() { done1 <- serverDisabled.Run(ctx, sT1) }()
	client1 := mcp.NewClient(&mcp.Implementation{Name: "c1", Version: "1"}, nil)
	cs1, err := client1.Connect(ctx, cT1, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools1, err := cs1.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools1.Tools {
		if tool.Name == ToolJudgeVisual {
			t.Fatal("robotgo_judge_visual must not be registered when AllowImageContent is false")
		}
	}
	_ = cs1.Close()
	cancel()
	if err := <-done1; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("serverDisabled.Run: %v", err)
	}

	// 2. With AllowImageContent, robotgo_judge_visual is advertised and forwards cleanly.
	serverEnabled, err := NewWithOptions(sess, Options{AllowImageContent: true})
	if err != nil {
		t.Fatal(err)
	}
	cT2, sT2 := mcp.NewInMemoryTransports()
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- serverEnabled.Run(ctx2, sT2) }()
	defer func() {
		cancel2()
		if err := <-done2; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("serverEnabled.Run: %v", err)
		}
	}()
	client2 := mcp.NewClient(&mcp.Implementation{Name: "c2", Version: "1"}, nil)
	cs2, err := client2.Connect(ctx2, cT2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs2.Close() }()

	res, err := cs2.CallTool(ctx2, &mcp.CallToolParams{
		Name: ToolJudgeVisual,
		Arguments: map[string]any{
			"observation_id": "observation-42",
			"questions": map[string]any{
				"ready": map[string]any{
					"kind":         "noul",
					"instructions": "Is the game ready?",
				},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("robotgo_judge_visual failed: %+v, %v", res, err)
	}
	var out VisualJudgmentOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Result == nil || !out.Result.AllPassed || out.Result.Provider != "typesafe-jev" {
		t.Fatalf("unexpected output: %+v", out)
	}
}
