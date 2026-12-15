package mcpserver

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

const (
	// ToolBatch plans or executes a policy-bounded sequence of actions, waits,
	// and an optional trailing desktop.view in one MCP roundtrip.
	ToolBatch = "robotgo_batch"
	// ToolInterrupt immediately preempts any in-flight action, wait, or batch
	// and deterministically releases all active session holds.
	ToolInterrupt = "robotgo_interrupt"
)

// BatchSession is the additive compound-batch extension implemented by
// *agent.Session.
type BatchSession interface {
	Session
	DryRunBatch(context.Context, agent.BatchRequest) (agent.BatchResult, error)
	ExecuteBatch(context.Context, agent.BatchRequest) (agent.BatchResult, *agent.View, error)
}

// InterruptSession is the additive out-of-band preemption extension implemented
// by *agent.Session.
type InterruptSession interface {
	Session
	Interrupt() (agent.InterruptResult, error)
}

// BatchInput is the strict input of robotgo_batch. An omitted mode is dry-run.
type BatchInput struct {
	Mode    ActMode            `json:"mode,omitempty"`
	Request agent.BatchRequest `json:"request"`
}

// BatchOutput is the structured output of robotgo_batch.
type BatchOutput struct {
	Result *agent.BatchResult `json:"result,omitempty"`
	Error  *ToolError         `json:"error,omitempty"`
}

// InterruptOutput is the structured output of robotgo_interrupt.
type InterruptOutput struct {
	Result *agent.InterruptResult `json:"result,omitempty"`
	Error  *ToolError             `json:"error,omitempty"`
}

func (s *Server) registerBatchAndInterruptTools() {
	openWorld := true
	destructive := true
	nondestructive := false

	if _, ok := s.adapter.session.(BatchSession); ok {
		mcp.AddTool(s.protocol, &mcp.Tool{
			Name:        ToolBatch,
			Title:       "Plan or execute a RobotGo action batch",
			Description: "Dry-run a policy-bounded sequence of actions, waits, and optional trailing desktop.view by default. Execution requires mode=execute, aborts fail-fast on error or interrupt, and deterministically releases batch-acquired holds on failure.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &openWorld},
		}, s.batch)
	}
	if _, ok := s.adapter.session.(InterruptSession); ok {
		mcp.AddTool(s.protocol, &mcp.Tool{
			Name:        ToolInterrupt,
			Title:       "Interrupt active RobotGo operation",
			Description: "Immediately preempt any in-flight wait, stepped move, drag, dwell action, or batch without blocking behind action serialization, and deterministically release all active session-owned holds.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &nondestructive, IdempotentHint: true, OpenWorldHint: &openWorld},
		}, s.interrupt)
	}
}

func (s *Server) batch(ctx context.Context, req *mcp.CallToolRequest, input BatchInput) (*mcp.CallToolResult, BatchOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), BatchOutput{Error: toolErr}, nil
	}
	batchSession, ok := session.(BatchSession)
	if !ok {
		return errorResult(), BatchOutput{Error: &ToolError{
			Code: agent.ErrorUnsupported, Message: "compound batch execution is unsupported",
		}}, nil
	}
	needsImageContent := input.Request.TrailingView != nil
	if !needsImageContent {
		for _, step := range input.Request.Steps {
			if step.VisualGuard != nil {
				needsImageContent = true
				break
			}
		}
	}
	if needsImageContent && !s.allowImageContent {
		return errorResult(), BatchOutput{Error: &ToolError{
			Code: agent.ErrorPolicyDenied, Message: "image content is disabled for this MCP server",
		}}, nil
	}

	mode := input.Mode
	if mode == "" {
		mode = ActModeDryRun
	}
	switch mode {
	case ActModeDryRun:
		res, err := batchSession.DryRunBatch(ctx, input.Request)
		if err != nil {
			return errorResult(), BatchOutput{Result: &res, Error: safeToolError(err)}, nil
		}
		return nil, BatchOutput{Result: &res}, nil
	case ActModeExecute:
		total := float64(len(input.Request.Steps))
		notifyProgress(ctx, req, 0, total, "starting batch execution")
		res, view, err := batchSession.ExecuteBatch(ctx, input.Request)
		notifyProgress(ctx, req, float64(len(res.Steps)), total, "batch execution finished")
		if err != nil {
			if view != nil {
				_ = view.Close()
			}
			return errorResult(), BatchOutput{Result: &res, Error: safeToolError(err)}, nil
		}
		if view == nil {
			return nil, BatchOutput{Result: &res}, nil
		}
		defer func() { _ = view.Close() }()
		if view.Metadata.Unchanged {
			return nil, BatchOutput{Result: &res}, nil
		}
		mimeType := view.Metadata.MIMEType
		if mimeType == "" {
			mimeType = agent.ViewMIMEType
		}
		imageContent := s.newClearingImageContent(nil, mimeType)
		if tracker, ok := ctx.Value(pendingImageTrackerKey{}).(*pendingImageTracker); ok {
			tracker.add(imageContent)
		}
		releaseTrailingViewObs := func() {
			if releaser, ok := session.(ObservationReleaseSession); ok && !view.Metadata.Unchanged {
				_ = releaser.ReleaseObservation(view.Metadata.ObservationID)
			}
		}
		if err := imageContent.take(view); err != nil {
			imageContent.clear()
			releaseTrailingViewObs()
			return errorResult(), BatchOutput{Result: &res, Error: safeToolError(err)}, nil
		}
		if ctx.Err() != nil {
			imageContent.clear()
			releaseTrailingViewObs()
			return errorResult(), BatchOutput{Result: &res, Error: safeToolError(ctx.Err())}, nil
		}
		output := BatchOutput{Result: &res}
		summary, err := json.Marshal(output)
		if err != nil {
			imageContent.clear()
			releaseTrailingViewObs()
			return errorResult(), BatchOutput{Error: safeToolError(errors.New("marshal batch summary"))}, nil
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: string(summary)},
				imageContent,
			},
		}, output, nil
	default:
		return errorResult(), BatchOutput{Error: &ToolError{
			Code:    agent.ErrorInvalidInput,
			Message: "batch mode must be dry-run or execute",
		}}, nil
	}
}

func (s *Server) interrupt(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, InterruptOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), InterruptOutput{Error: toolErr}, nil
	}
	interruptSession, ok := session.(InterruptSession)
	if !ok {
		return errorResult(), InterruptOutput{Error: &ToolError{
			Code: agent.ErrorUnsupported, Message: "interrupt is unsupported",
		}}, nil
	}
	res, err := interruptSession.Interrupt()
	if err != nil {
		return errorResult(), InterruptOutput{Result: &res, Error: safeToolError(err)}, nil
	}
	return nil, InterruptOutput{Result: &res}, nil
}
