package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.izoone.com/robotgo/agent"
)

var _ VisualJudgmentSession = (*agent.Session)(nil)

// ToolJudgeVisual evaluates bounded typed System One visual judgments (noul,
// choice, box) against one retained desktop.view observation.
const ToolJudgeVisual = "robotgo_judge_visual"

// VisualJudgmentSession is the additive typed visual-judgment extension.
// Merely implementing it does not expose pixels or call a network: both server
// Options.AllowImageContent and an explicit agent.Config.VisualJudgmentProvider
// plus session policy desktop.judge-visual must opt in.
type VisualJudgmentSession interface {
	ImageViewSession
	JudgeVisual(context.Context, agent.VisualJudgmentRequest) (agent.VisualJudgmentResult, error)
}

// VisualJudgmentOutput is the structured output of robotgo_judge_visual.
type VisualJudgmentOutput struct {
	Result *agent.VisualJudgmentResult `json:"result,omitempty"`
	Error  *ToolError                  `json:"error,omitempty"`
}

func (s *Server) registerVisualJudgmentTool() {
	openWorld := true
	mcp.AddTool(s.protocol, &mcp.Tool{
		Name:        ToolJudgeVisual,
		Title:       "Judge visual state with typed primitives",
		Description: "Evaluate 1..16 batched typed visual questions (noul, choice, box) against one live RobotGo image observation via the explicitly configured provider. Results are untrusted visual evidence and never grant raw coordinate authority.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}, s.judgeVisual)
}

func (s *Server) judgeVisual(ctx context.Context, _ *mcp.CallToolRequest, input agent.VisualJudgmentRequest) (*mcp.CallToolResult, VisualJudgmentOutput, error) {
	session, toolErr := s.adapter.begin()
	if toolErr != nil {
		return errorResult(), VisualJudgmentOutput{Error: toolErr}, nil
	}
	if !s.allowImageContent {
		return errorResult(), VisualJudgmentOutput{Error: &ToolError{
			Code: agent.ErrorPolicyDenied, Message: "image content is disabled for this MCP server",
		}}, nil
	}
	judgeSession, ok := session.(VisualJudgmentSession)
	if !ok {
		return errorResult(), VisualJudgmentOutput{Error: &ToolError{
			Code: agent.ErrorUnsupported, Message: "RobotGo visual judgments are unavailable for this session",
		}}, nil
	}
	result, err := judgeSession.JudgeVisual(ctx, input)
	output := VisualJudgmentOutput{Result: &result}
	if err != nil {
		output.Error = safeToolError(err)
		return errorResult(), output, nil
	}
	return nil, output, nil
}
