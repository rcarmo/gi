package turn

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rcarmo/gi/internal/turnruntime"
	goai "github.com/rcarmo/go-ai"
	"github.com/rcarmo/go-ai/durable"
)

// beforeDurableTool runs Gi's configured approval hooks before the durable
// scheduler records the tool intent. Denied or invalid calls never execute.
func (e *Engine) beforeDurableTool(ctx context.Context, call goai.ToolCall, api *durable.HookAPI) (*durable.BeforeToolResult, error) {
	sessionID, err := turnruntime.HostSession(ctx, api)
	if err != nil {
		return nil, err
	}
	turnID, _, err := e.store.GetSessionActiveTurn(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if turnID == "" {
		return nil, errors.New("durable tool does not have an active Gi turn")
	}
	turn, err := e.store.GetTurn(ctx, turnID)
	if err != nil {
		return nil, err
	}
	if allowed, restricted := durableToolScope(turn.Metadata); restricted && !slices.Contains(allowed, call.Name) {
		return &durable.BeforeToolResult{Block: "tool not allowed in this subturn"}, nil
	}
	agent, err := e.store.RequireSessionIdentityRuntime(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	model, _ := turn.Metadata["model"].(string)
	changed := false
	for _, name := range []string{HookToolCall, HookApproveTool} {
		resp, err := e.emitHook(ctx, HookRequest{Name: name, SessionID: sessionID, TurnID: turnID, AgentID: agent.AgentID, Model: model, ToolCall: &call})
		if err != nil {
			return nil, err
		}
		if abort := hookAbortFromResponse(resp, "tool interrupted by hook"); abort != nil {
			return &durable.BeforeToolResult{Block: abort.Error()}, nil
		}
		if resp.Block {
			reason := resp.Reason
			if reason == "" {
				reason = "tool denied by hook"
			}
			return &durable.BeforeToolResult{Block: reason}, nil
		}
		if resp.ToolCall != nil {
			if resp.ToolCall.Name != call.Name || resp.ToolCall.ID != call.ID {
				return nil, fmt.Errorf("durable approval cannot replace the tool identity for %q", call.Name)
			}
			if resp.ToolCall.ArgumentsError != "" {
				return nil, errors.New(resp.ToolCall.ArgumentsError)
			}
			call.Arguments = resp.ToolCall.Arguments
			changed = true
		}
	}
	if changed {
		if call.Arguments == nil {
			call.Arguments = map[string]any{}
		}
		return &durable.BeforeToolResult{Arguments: call.Arguments}, nil
	}
	return nil, nil
}
