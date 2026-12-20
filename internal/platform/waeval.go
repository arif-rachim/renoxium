package platform

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
)

// AgentEvalReply answers one customer message with the tenant's real
// profile, knowledge and prompt and the given model, as the agent would,
// without storing or sending anything; a handover is reported in tools but
// changes no conversation. For renoxium wa-eval.
func (p *Platform) AgentEvalReply(ctx context.Context, tenantID string, model llm.Model, message string) (text string, tools []string, err error) {
	profile, err := p.AgentProfile(tenantID)
	if err != nil {
		return "", nil, err
	}
	knowledge, err := p.Knowledge(tenantID)
	if err != nil {
		return "", nil, err
	}
	history := []WAMessage{{Direction: "in", Kind: "text", Body: message, Author: "customer", At: time.Now()}}
	req := buildAgentRequest(profile, knowledge, history, nil, "")
	for step := 0; step < AgentMaxSteps; step++ {
		resp, err := model.Complete(ctx, req)
		if err != nil {
			return "", tools, err
		}
		if resp.StopReason == "refusal" {
			return "", tools, errors.New("the model declined to answer")
		}
		if len(resp.ToolCalls) == 0 {
			return strings.TrimSpace(resp.Text), tools, nil
		}
		req.Messages = append(req.Messages, llm.Message{Role: "assistant", Text: resp.Text, ToolCalls: resp.ToolCalls, Opaque: resp.Opaque})
		var results []llm.ToolResult
		for _, call := range resp.ToolCalls {
			tools = append(tools, call.Name)
			res := llm.ToolResult{CallID: call.ID, Content: "handed over"}
			if call.Name != handoverTool.Name {
				res = llm.ToolResult{CallID: call.ID, Content: "unknown tool", IsError: true}
			}
			results = append(results, res)
		}
		req.Messages = append(req.Messages, llm.Message{Role: "user", ToolResults: results})
	}
	return "", tools, errors.New("no final answer within the step limit")
}
