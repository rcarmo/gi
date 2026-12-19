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
func (e *Engine) beforeDurableCompact(ctx context.Context, input durable.BeforeCompactInput, api *durable.HookAPI) (*durable.CompactionDecision, error) {
	sessionID, err := turnruntime.HostSession(ctx, api)
	if err != nil {
		return nil, err
	}
	turnID, claim, err := e.store.GetSessionActiveTurn(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	turn, err := e.store.GetTurn(ctx, turnID)
	if err != nil {
		return nil, err
	}
	agent, err := e.store.RequireSessionIdentityRuntime(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	model, _ := turn.Metadata["model"].(string)
	messages := make([]goai.Message, 0, len(input.Messages))
	for _, receipt := range input.Messages {
		messages = append(messages, goai.Message{Role: receipt.Role, Content: receipt.Content, Timestamp: receipt.Timestamp})
	}
	if input.Reason != "manual" {
		if task, ok, lookupErr := api.Task(ctx, api.TaskID()); lookupErr == nil && ok && task.Owner != 0 && !task.Background {
			e.startAutomaticCompactionView(ctx, sessionID, turnID, claim, task.ID, input.Reason, messages)
		}
	}
	payload := map[string]any{"reason": input.Reason, "first_kept_entry": durableEntryString(input.FirstKept), "entries": len(input.Entries)}
	if input.Instructions != nil {
		payload["instructions"] = *input.Instructions
	}
	resp, err := e.emitHook(ctx, HookRequest{Name: HookSessionBeforeCompact, SessionID: sessionID, TurnID: turnID, AgentID: agent.AgentID, Model: model, Payload: payload, Messages: messages})
	if err != nil {
		return nil, err
	}
	decision := &durable.CompactionDecision{Decline: resp.Cancel || resp.Block}
	if summary, ok := resp.Payload["summary"].(string); ok {
		decision.Summary = &summary
	}
	return decision, nil
}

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
