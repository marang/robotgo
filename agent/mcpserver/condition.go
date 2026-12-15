package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

var _ VisualConditionSession = (*agent.Session)(nil)
var _ VisualWaitSession = (*agent.Session)(nil)

const (
	// ToolFind evaluates a visual condition against one explicit observation.
	ToolFind = "robotgo_find"
	// ToolWait performs one policy-bounded visual wait over an explicit region.
	ToolWait = "robotgo_wait"
	// ToolWaitChange waits for a region to change relative to a baseline.
	ToolWaitChange = "robotgo_wait_change"
	// ToolWaitStable waits for a region to remain stable within a noise floor.
	ToolWaitStable = "robotgo_wait_stable"
	// ToolReleaseObservation zeroes and removes one retained observation.
	ToolReleaseObservation = "robotgo_release_observation"
)

// FindOutput is the privacy-reduced output of robotgo_find.
type FindOutput struct {
	Result *agent.FindColorResult `json:"result,omitempty"`
	Error  *ToolError             `json:"error,omitempty"`
}

// WaitOutput is the privacy-reduced output of robotgo_wait.
type WaitOutput struct {
	Result *agent.WaitColorResult `json:"result,omitempty"`
	Error  *ToolError             `json:"error,omitempty"`
}

// WaitVisualOutput is the privacy-reduced output of robotgo_wait_change and
// robotgo_wait_stable.
type WaitVisualOutput struct {
	Result *agent.WaitVisualResult `json:"result,omitempty"`
	Error  *ToolError              `json:"error,omitempty"`
}

// ReleaseObservationInput identifies session-owned capture state to zero.
type ReleaseObservationInput struct {
	ObservationID string `json:"observation_id"`
}

// ReleaseObservationOutput confirms that no retained observation with the
// requested ID remains. Releasing the same valid ID repeatedly is successful.
type ReleaseObservationOutput struct {
	Released bool       `json:"released"`
	Error    *ToolError `json:"error,omitempty"`
}

func (s *Server) registerConditionTools() {
	closedWorld := false
	openWorld := true

	mcp.AddTool(s.protocol, &mcp.Tool{
		Name:        ToolFind,
		Title:       "Find a color in an observation",
		Description: "Evaluate one typed color condition against an explicit live RobotGo observation. This never captures the desktop and returns no pixels, digest, or target color.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closedWorld},
	}, s.find)

	mcp.AddTool(s.protocol, &mcp.Tool{
		Name:        ToolWait,
		Title:       "Wait for a color in a region",
		Description: "Perform a finite, policy-bounded visual wait over one explicit display region. A match retains one in-memory observation until it is released or the session closes.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}, s.wait)

	if _, ok := s.adapter.session.(VisualWaitSession); ok {
		mcp.AddTool(s.protocol, &mcp.Tool{
			Name:        ToolWaitChange,
			Title:       "Wait for a visual change in a region",
			Description: "Wait until pixels in one explicit display region change relative to a baseline observation or initial frame. Event-driven when the Wayland damage ring is enabled.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
		}, s.waitChange)

		mcp.AddTool(s.protocol, &mcp.Tool{
			Name:        ToolWaitStable,
			Title:       "Wait for a region to become visually stable",
			Description: "Wait until pixels in one explicit display region remain within a noise floor for a consecutive duration. Event-driven when the Wayland damage ring is enabled.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
		}, s.waitStable)
	}
}

func (s *Server) registerReleaseTool() {
	closedWorld := false
	nondestructive := false
	mcp.AddTool(s.protocol, &mcp.Tool{
		Name:        ToolReleaseObservation,
		Title:       "Release a RobotGo observation",
		Description: "Idempotently zero and remove one retained in-memory observation. No desktop backend is contacted.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &nondestructive, IdempotentHint: true, OpenWorldHint: &closedWorld},
	}, s.releaseObservation)
}

func (s *Server) find(ctx context.Context, _ *mcp.CallToolRequest, input agent.FindColorRequest) (*mcp.CallToolResult, FindOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), FindOutput{Error: toolErr}, nil
	}
	visual, toolErr := visualConditionSession(session)
	if toolErr != nil {
		return errorResult(), FindOutput{Error: toolErr}, nil
	}
	result, err := visual.FindColor(ctx, input)
	output := FindOutput{Result: &result}
	if err != nil {
		output.Error = safeToolError(err)
		return errorResult(), output, nil
	}
	return nil, output, nil
}

func (s *Server) wait(ctx context.Context, req *mcp.CallToolRequest, input agent.WaitColorRequest) (*mcp.CallToolResult, WaitOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), WaitOutput{Error: toolErr}, nil
	}
	visual, toolErr := visualConditionSession(session)
	if toolErr != nil {
		return errorResult(), WaitOutput{Error: toolErr}, nil
	}
	notifyProgress(ctx, req, 0, 1, "waiting for color condition")
	result, err := visual.WaitColor(ctx, input)
	notifyProgress(ctx, req, 1, 1, "color wait finished")
	output := WaitOutput{Result: &result}
	if err != nil {
		output.Error = safeToolError(err)
		return errorResult(), output, nil
	}
	return nil, output, nil
}

func (s *Server) releaseObservation(_ context.Context, _ *mcp.CallToolRequest, input ReleaseObservationInput) (*mcp.CallToolResult, ReleaseObservationOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), ReleaseObservationOutput{Error: toolErr}, nil
	}
	releaser, toolErr := observationReleaseSession(session)
	if toolErr != nil {
		return errorResult(), ReleaseObservationOutput{Error: toolErr}, nil
	}
	if err := releaser.ReleaseObservation(input.ObservationID); err != nil {
		return errorResult(), ReleaseObservationOutput{Error: safeToolError(err)}, nil
	}
	return nil, ReleaseObservationOutput{Released: true}, nil
}

func observationReleaseSession(session Session) (ObservationReleaseSession, *ToolError) {
	releaser, ok := session.(ObservationReleaseSession)
	if !ok {
		return nil, &ToolError{Code: agent.ErrorUnsupported, Message: "RobotGo observation release is unavailable for this session"}
	}
	return releaser, nil
}

func (s *Server) waitChange(ctx context.Context, req *mcp.CallToolRequest, input agent.WaitChangeRequest) (*mcp.CallToolResult, WaitVisualOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), WaitVisualOutput{Error: toolErr}, nil
	}
	visual, toolErr := visualWaitSession(session)
	if toolErr != nil {
		return errorResult(), WaitVisualOutput{Error: toolErr}, nil
	}
	notifyProgress(ctx, req, 0, 1, "waiting for region change")
	result, err := visual.WaitChange(ctx, input)
	notifyProgress(ctx, req, 1, 1, "region change wait finished")
	output := WaitVisualOutput{Result: &result}
	if err != nil {
		output.Error = safeToolError(err)
		return errorResult(), output, nil
	}
	return nil, output, nil
}

func (s *Server) waitStable(ctx context.Context, req *mcp.CallToolRequest, input agent.WaitStableRequest) (*mcp.CallToolResult, WaitVisualOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), WaitVisualOutput{Error: toolErr}, nil
	}
	visual, toolErr := visualWaitSession(session)
	if toolErr != nil {
		return errorResult(), WaitVisualOutput{Error: toolErr}, nil
	}
	notifyProgress(ctx, req, 0, 1, "waiting for region stability")
	result, err := visual.WaitStable(ctx, input)
	notifyProgress(ctx, req, 1, 1, "region stability wait finished")
	output := WaitVisualOutput{Result: &result}
	if err != nil {
		output.Error = safeToolError(err)
		return errorResult(), output, nil
	}
	return nil, output, nil
}

func visualWaitSession(session Session) (VisualWaitSession, *ToolError) {
	visual, ok := session.(VisualWaitSession)
	if !ok {
		return nil, &ToolError{Code: agent.ErrorUnsupported, Message: "RobotGo visual change/stability waits are unavailable for this session"}
	}
	return visual, nil
}

func visualConditionSession(session Session) (VisualConditionSession, *ToolError) {
	visual, ok := session.(VisualConditionSession)
	if !ok {
		return nil, &ToolError{Code: agent.ErrorUnsupported, Message: "RobotGo visual conditions are unavailable for this session"}
	}
	return visual, nil
}
